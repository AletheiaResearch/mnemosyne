package openclaw

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/AletheiaResearch/mnemosyne/internal/schema"
	"github.com/AletheiaResearch/mnemosyne/internal/source"
)

type probeError struct {
	path string
	err  error
}

type Source struct {
	root string

	mu                 sync.Mutex
	groupIndex         map[string][]string
	unreadableFiles    []probeError
	reportedUnreadable bool
	groupIndexOK       bool
}

func New(root string) *Source {
	if root == "" {
		root = source.Expand("~/.openclaw/agents")
	}
	return &Source{root: root}
}

func (s *Source) Name() string {
	return "openclaw"
}

func (s *Source) sessionFiles(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return source.CollectFiles(s.root, func(path string, _ os.DirEntry) bool {
		return filepath.Ext(path) == ".jsonl" && filepath.Base(filepath.Dir(path)) == "sessions"
	})
}

func (s *Source) probeGrouping(path string) (string, error) {
	cwd := source.EstimateUnknownLabel(s.Name())
	err := source.ReadJSONLines(path, func(line int, raw []byte) error {
		if line != 1 {
			return os.ErrClosed
		}
		var header map[string]any
		if err := json.Unmarshal(raw, &header); err != nil {
			return os.ErrClosed
		}
		candidate := source.ExtractString(header, "cwd")
		if strings.TrimSpace(candidate) != "" {
			cwd = candidate
		}
		return os.ErrClosed
	})
	if err != nil && err != os.ErrClosed {
		return cwd, err
	}
	return cwd, nil
}

func (s *Source) buildIndex(ctx context.Context) (map[string][]string, []probeError, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.groupIndexOK {
		return s.groupIndex, s.unreadableFiles, nil
	}

	files, err := s.sessionFiles(ctx)
	if err != nil {
		return nil, nil, err
	}

	index := make(map[string][]string)
	var unreadable []probeError
	for _, path := range files {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		groupID, probeErr := s.probeGrouping(path)
		if probeErr != nil {
			unreadable = append(unreadable, probeError{path: path, err: probeErr})
			index[source.EstimateUnknownLabel(s.Name())] = append(index[source.EstimateUnknownLabel(s.Name())], path)
			continue
		}
		index[groupID] = append(index[groupID], path)
	}
	s.groupIndex = index
	s.unreadableFiles = unreadable
	s.groupIndexOK = true
	return s.groupIndex, s.unreadableFiles, nil
}

func (s *Source) Discover(ctx context.Context) ([]source.Grouping, error) {
	index, _, err := s.buildIndex(ctx)
	if err != nil {
		return nil, err
	}

	groupings := make([]source.Grouping, 0, len(index))
	for id, paths := range index {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var bytes int64
		for _, path := range paths {
			if info, err := os.Stat(path); err == nil {
				bytes += info.Size()
			}
		}
		displayLabel := id
		if id != source.EstimateUnknownLabel(s.Name()) {
			displayLabel = "openclaw:" + source.DisplayLabelFromPath(id)
		}
		groupings = append(groupings, source.Grouping{
			ID:               id,
			DisplayLabel:     displayLabel,
			Origin:           s.Name(),
			EstimatedRecords: len(paths),
			EstimatedBytes:   bytes,
		})
	}
	return groupings, nil
}

func (s *Source) Extract(ctx context.Context, grouping source.Grouping, extractCtx source.ExtractionContext, emit func(schema.Record) error) error {
	index, unreadable, err := s.buildIndex(ctx)
	if err != nil {
		return err
	}

	var toReport []probeError
	if len(unreadable) > 0 {
		s.mu.Lock()
		if !s.reportedUnreadable {
			s.reportedUnreadable = true
			toReport = unreadable
		}
		s.mu.Unlock()
	}
	unreadableSet := make(map[string]struct{}, len(unreadable))
	for _, item := range unreadable {
		unreadableSet[item.path] = struct{}{}
	}
	for _, item := range toReport {
		source.ReportWarning(extractCtx, "openclaw skipped %s: %v", item.path, item.err)
	}

	for _, path := range index[grouping.ID] {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, alreadyFailed := unreadableSet[path]; alreadyFailed {
			continue
		}
		record, err := s.parseFile(path)
		if err != nil {
			source.ReportWarning(extractCtx, "openclaw skipped %s: %v", path, err)
			continue
		}
		switch {
		case grouping.ID == source.EstimateUnknownLabel(s.Name()):
			if strings.TrimSpace(record.WorkingDir) != "" {
				continue
			}
		case record.WorkingDir != grouping.ID:
			continue
		}
		record.Grouping = grouping.DisplayLabel
		if err := emit(record); err != nil {
			return err
		}
	}
	return nil
}

func (s *Source) LookupSession(ctx context.Context, sessionID string) (schema.Record, bool, error) {
	files, err := s.sessionFiles(ctx)
	if err != nil {
		return schema.Record{}, false, err
	}
	for _, path := range files {
		if err := ctx.Err(); err != nil {
			return schema.Record{}, false, err
		}
		record, err := s.parseFile(path)
		if err != nil {
			continue
		}
		if record.RecordID == sessionID {
			return record, true, nil
		}
	}
	return schema.Record{}, false, nil
}

func (s *Source) parseFile(path string) (schema.Record, error) {
	lines := make([]map[string]any, 0)
	err := source.ReadJSONLines(path, func(_ int, raw []byte) error {
		line, err := source.DecodeJSONObject(raw)
		if err != nil {
			return nil
		}
		lines = append(lines, line)
		return nil
	})
	if err != nil || len(lines) == 0 {
		return schema.Record{}, err
	}

	header := lines[0]
	if source.ExtractString(header, "type") != "session" {
		return schema.Record{}, os.ErrInvalid
	}

	results := make(map[string]*schema.ToolOutput)
	for _, line := range lines[1:] {
		if source.ExtractString(line, "type") != "message" {
			continue
		}
		message := source.ExtractMap(line, "message")
		if source.ExtractString(message, "role") != "toolResult" {
			continue
		}
		content := make([]schema.ContentBlock, 0)
		for _, item := range source.ExtractSlice(message, "content") {
			block, ok := item.(map[string]any)
			if !ok {
				continue
			}
			content = append(content, schema.ContentBlock{
				Type: "text",
				Text: source.ExtractString(block, "text"),
			})
		}
		results[source.ExtractString(message, "toolCallId")] = &schema.ToolOutput{
			Content: content,
			Text:    joinBlockText(content),
		}
	}

	record := schema.Record{
		RecordID:   source.ExtractString(header, "id"),
		Origin:     s.Name(),
		WorkingDir: source.ExtractString(header, "cwd"),
		StartedAt:  source.NormalizeTimestamp(header["timestamp"]),
		Model:      "openclaw/unknown",
		Turns:      make([]schema.Turn, 0),
	}

	for _, line := range lines[1:] {
		switch source.ExtractString(line, "type") {
		case "model_change":
			provider := source.ExtractString(line, "provider")
			modelID := source.ExtractString(line, "modelId")
			record.Model = strings.Trim(strings.TrimSpace(provider+"/"+modelID), "/")
		case "message":
			message := source.ExtractMap(line, "message")
			role := source.ExtractString(message, "role")
			switch role {
			case "user", "assistant":
				turn := schema.Turn{
					Role:      role,
					Timestamp: source.NormalizeTimestamp(line["timestamp"]),
				}
				for _, item := range source.ExtractSlice(message, "content") {
					block, ok := item.(map[string]any)
					if !ok {
						continue
					}
					switch source.ExtractString(block, "type") {
					case "text":
						turn.Text += source.ExtractString(block, "text")
					case "thinking":
						if turn.Reasoning != "" {
							turn.Reasoning += "\n"
						}
						turn.Reasoning += source.ExtractString(block, "text")
					case "toolCall":
						call := schema.ToolCall{
							Tool:   source.ExtractString(block, "name"),
							Input:  source.JSONString(source.ExtractString(block, "arguments")),
							Output: results[source.ExtractString(block, "id")],
						}
						if call.Output != nil && strings.Contains(strings.ToLower(joinBlockText(call.Output.Content)), "error") {
							call.Status = "error"
						} else {
							call.Status = "success"
						}
						turn.ToolCalls = append(turn.ToolCalls, call)
					}
				}
				record.Turns = append(record.Turns, turn)
				record.EndedAt = source.LatestTimestamp(record.EndedAt, turn.Timestamp)
			}
		case "bashExecution":
			exitCode := 1
			if value, ok := line["exitCode"].(float64); ok {
				exitCode = int(value)
			}
			status := "error"
			if exitCode == 0 {
				status = "success"
			}
			record.Turns = append(record.Turns, schema.Turn{
				Role:      "assistant",
				Timestamp: source.NormalizeTimestamp(line["timestamp"]),
				ToolCalls: []schema.ToolCall{{
					Tool: "bash",
					Input: map[string]any{
						"command": source.ExtractString(line, "command"),
					},
					Output: &schema.ToolOutput{
						Text: source.ExtractString(line, "output"),
						Raw: map[string]any{
							"exit_code": exitCode,
						},
					},
					Status: status,
				}},
			})
		}
	}

	record.Usage = schema.Usage{
		UserTurns:      source.CountTurns(record.Turns, "user"),
		AssistantTurns: source.CountTurns(record.Turns, "assistant"),
		ToolCalls:      source.CountToolCalls(record.Turns),
	}
	if record.EndedAt == "" {
		record.EndedAt = record.StartedAt
	}
	return record, nil
}

func joinBlockText(blocks []schema.ContentBlock) string {
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.Join(parts, "\n")
}

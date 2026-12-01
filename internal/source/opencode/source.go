package opencode

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/AletheiaResearch/mnemosyne/internal/schema"
	"github.com/AletheiaResearch/mnemosyne/internal/source"
)

type Source struct {
	dbPath string
}

func New(dbPath string) *Source {
	if dbPath == "" {
		dbPath = defaultPath()
	}
	return &Source{dbPath: dbPath}
}

func (s *Source) Name() string {
	return "opencode"
}

func (s *Source) Discover(ctx context.Context) ([]source.Grouping, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db, err := source.OpenSQLite(s.dbPath)
	if err != nil {
		return nil, nil
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, `select coalesce(directory, ''), count(*) from session group by coalesce(directory, '')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	totalSessions := 0
	type aggregate struct {
		count int
	}
	grouped := make(map[string]aggregate)
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var directory string
		var count int
		if err := rows.Scan(&directory, &count); err != nil {
			continue
		}
		grouped[directory] = aggregate{count: count}
		totalSessions += count
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var fileSize int64
	if info, err := os.Stat(s.dbPath); err == nil {
		fileSize = info.Size()
	}

	groupings := make([]source.Grouping, 0, len(grouped))
	for id, agg := range grouped {
		groupID := id
		if groupID == "" {
			groupID = source.EstimateUnknownLabel(s.Name())
		}
		displayLabel := groupID
		if groupID != source.EstimateUnknownLabel(s.Name()) {
			displayLabel = "opencode:" + filepath.Base(groupID)
		}
		size := int64(0)
		if totalSessions > 0 {
			size = fileSize / int64(totalSessions) * int64(agg.count)
		}
		groupings = append(groupings, source.Grouping{
			ID:               groupID,
			DisplayLabel:     displayLabel,
			Origin:           s.Name(),
			EstimatedRecords: agg.count,
			EstimatedBytes:   size,
		})
	}
	return groupings, nil
}

func (s *Source) Extract(ctx context.Context, grouping source.Grouping, _ source.ExtractionContext, emit func(schema.Record) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db, err := source.OpenSQLite(s.dbPath)
	if err != nil {
		return nil
	}
	defer db.Close()

	targetDir := grouping.ID
	if targetDir == source.EstimateUnknownLabel(s.Name()) {
		targetDir = ""
	}
	rows, err := db.QueryContext(ctx, `select id, coalesce(directory, ''), time_created, time_updated from session where coalesce(directory, '') = ?`, targetDir)
	if err != nil {
		return err
	}

	type sessionRow struct {
		id        string
		directory string
		createdAt any
		updatedAt any
	}
	var sessions []sessionRow
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			rows.Close()
			return err
		}
		var row sessionRow
		if err := rows.Scan(&row.id, &row.directory, &row.createdAt, &row.updatedAt); err != nil {
			continue
		}
		sessions = append(sessions, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, sess := range sessions {
		if err := ctx.Err(); err != nil {
			return err
		}
		record, err := s.extractSession(ctx, db, sess.id, grouping.DisplayLabel, sess.directory, sess.createdAt, sess.updatedAt)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		if len(record.Turns) == 0 {
			continue
		}
		if err := emit(record); err != nil {
			return err
		}
	}
	return nil
}

func (s *Source) LookupSession(ctx context.Context, sessionID string) (schema.Record, bool, error) {
	if err := ctx.Err(); err != nil {
		return schema.Record{}, false, err
	}
	db, err := source.OpenSQLite(s.dbPath)
	if err != nil {
		return schema.Record{}, false, nil
	}
	defer db.Close()

	var directory string
	var createdAt any
	var updatedAt any
	if err := db.QueryRowContext(ctx, `select coalesce(directory, ''), time_created, time_updated from session where id = ?`, sessionID).Scan(&directory, &createdAt, &updatedAt); err != nil {
		if err == sql.ErrNoRows {
			return schema.Record{}, false, nil
		}
		return schema.Record{}, false, err
	}
	record, err := s.extractSession(ctx, db, sessionID, "", directory, createdAt, updatedAt)
	if err != nil {
		return schema.Record{}, false, err
	}
	return record, len(record.Turns) > 0, nil
}

func (s *Source) extractSession(ctx context.Context, db *sql.DB, sessionID, grouping, directory string, createdAt, updatedAt any) (schema.Record, error) {
	if err := ctx.Err(); err != nil {
		return schema.Record{}, err
	}
	record := schema.Record{
		RecordID:   sessionID,
		Origin:     s.Name(),
		Grouping:   grouping,
		Model:      "opencode/unknown",
		WorkingDir: directory,
		StartedAt:  source.NormalizeTimestamp(createdAt),
		EndedAt:    source.NormalizeTimestamp(updatedAt),
		Turns:      make([]schema.Turn, 0),
	}

	type messageRow struct {
		id      string
		raw     []byte
		created any
	}
	rows, err := db.QueryContext(ctx, `select id, data, time_created from message where session_id = ? order by time_created asc, rowid asc`, sessionID)
	if err != nil {
		return record, err
	}
	var messages []messageRow
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			rows.Close()
			return record, err
		}
		var msg messageRow
		if err := rows.Scan(&msg.id, &msg.raw, &msg.created); err != nil {
			continue
		}
		messages = append(messages, msg)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return record, err
	}
	rows.Close()

	partsByMessage := make(map[string][][]byte, len(messages))
	partRows, err := db.QueryContext(ctx, `select p.message_id, p.data from part p join message m on p.message_id = m.id where m.session_id = ? order by p.time_created asc, p.rowid asc`, sessionID)
	if err != nil {
		if ctx.Err() != nil {
			return record, ctx.Err()
		}
		return record, err
	}
	for partRows.Next() {
		if err := ctx.Err(); err != nil {
			partRows.Close()
			return record, err
		}
		var messageID string
		var partRaw []byte
		if err := partRows.Scan(&messageID, &partRaw); err != nil {
			continue
		}
		partsByMessage[messageID] = append(partsByMessage[messageID], append([]byte(nil), partRaw...))
	}
	if err := partRows.Err(); err != nil {
		partRows.Close()
		return record, err
	}
	partRows.Close()

	for _, msg := range messages {
		if err := ctx.Err(); err != nil {
			return record, err
		}
		payload, err := source.DecodeJSONObject(msg.raw)
		if err != nil {
			continue
		}
		role := source.ExtractString(payload, "role")
		turn := schema.Turn{
			Role:      role,
			Timestamp: source.NormalizeTimestamp(msg.created),
		}

		if model := source.ExtractMap(payload, "model"); model != nil {
			provider := source.ExtractString(model, "providerID")
			modelID := source.ExtractString(model, "modelID")
			record.Model = source.FirstNonEmpty(strings.Trim(strings.TrimSpace(provider+"/"+modelID), "/"), record.Model)
		}
		if tokens := source.ExtractMap(payload, "tokens"); tokens != nil {
			record.Usage.InputTokens += source.IntNumber(tokens["input"])
			record.Usage.OutputTokens += source.IntNumber(tokens["output"])
			if cache := source.ExtractMap(tokens, "cache"); cache != nil {
				record.Usage.InputTokens += source.IntNumber(cache["read"]) + source.IntNumber(cache["write"])
			}
		}

		for _, partRaw := range partsByMessage[msg.id] {
			part, err := source.DecodeJSONObject(partRaw)
			if err != nil {
				continue
			}
			switch source.ExtractString(part, "type") {
			case "text":
				turn.Text += source.ExtractString(part, "text")
			case "reasoning":
				if turn.Reasoning != "" {
					turn.Reasoning += "\n"
				}
				turn.Reasoning += source.ExtractString(part, "text")
			case "tool":
				state := source.ExtractMap(part, "state")
				status := source.ExtractString(state, "status")
				if status == "completed" {
					status = "success"
				}
				call := schema.ToolCall{
					Tool:   source.ExtractString(part, "tool"),
					Input:  state["input"],
					Status: status,
				}
				if output := state["output"]; output != nil {
					call.Output = &schema.ToolOutput{Raw: output}
					if text, ok := output.(string); ok {
						call.Output.Text = text
					}
				}
				turn.ToolCalls = append(turn.ToolCalls, call)
			case "file":
				urlValue := source.ExtractString(part, "url")
				block := schema.ContentBlock{
					Type:      source.AttachmentType(source.ExtractString(part, "mime")),
					MediaType: source.ExtractString(part, "mime"),
				}
				switch {
				case strings.HasPrefix(urlValue, "data:"):
					block.Data = urlValue
				default:
					block.URL = urlValue
				}
				turn.Attachments = append(turn.Attachments, block)
			}
		}

		if turn.Text != "" || turn.Reasoning != "" || len(turn.ToolCalls) > 0 || len(turn.Attachments) > 0 {
			record.Turns = append(record.Turns, turn)
		}
		record.StartedAt = source.EarliestTimestamp(record.StartedAt, turn.Timestamp)
		record.EndedAt = source.LatestTimestamp(record.EndedAt, turn.Timestamp)
	}

	record.Usage.UserTurns = source.CountTurns(record.Turns, "user")
	record.Usage.AssistantTurns = source.CountTurns(record.Turns, "assistant")
	record.Usage.ToolCalls = source.CountToolCalls(record.Turns)
	return record, nil
}

func defaultPath() string {
	home := source.HomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "opencode", "opencode.db")
	}
	return filepath.Join(home, ".local", "share", "opencode", "opencode.db")
}

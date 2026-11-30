// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"time"
)

// Usage is what one transcript says about the size of its session.
// Context is the input of one turn: fresh input, cache writes and cache
// reads together.
type Usage struct {
	First        time.Time // earliest timestamp
	Turns        int       // distinct assistant messages
	FirstContext int64     // context of the first turn
	MaxContext   int64     // largest context of any turn
	LastContext  int64     // context of the last turn
	Input        int64
	Output       int64
	CacheWrite   int64
	CacheRead    int64
	// Tools holds the tool results this transcript received, by the
	// name of the tool that produced them.
	Tools map[string]ToolResults
}

// ToolResults counts the results of one tool and their size as JSON.
type ToolResults struct {
	Calls int
	Bytes int64
}

type tokens struct {
	Input      int64 `json:"input_tokens"`
	Output     int64 `json:"output_tokens"`
	CacheWrite int64 `json:"cache_creation_input_tokens"`
	CacheRead  int64 `json:"cache_read_input_tokens"`
}

func (t tokens) context() int64 { return t.Input + t.CacheWrite + t.CacheRead }

type usageRecord struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Usage   *tokens         `json:"usage"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type block struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
}

// ReadUsage reads one transcript. Each message id counts once, with the
// usage of its last line, in the order the ids first appear. Lines that
// are not valid JSON are skipped. A result whose tool call is not in
// the transcript is counted under "?".
func ReadUsage(r io.Reader) (Usage, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	u := Usage{Tools: map[string]ToolResults{}}
	var order []string
	turns := map[string]tokens{}
	names := map[string]string{}
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var rec usageRecord
			if json.Unmarshal(line, &rec) == nil {
				u.add(rec, &order, turns, names)
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return u, err
		}
	}
	for i, id := range order {
		t := turns[id]
		c := t.context()
		if i == 0 {
			u.FirstContext = c
		}
		u.MaxContext = max(u.MaxContext, c)
		u.LastContext = c
		u.Input += t.Input
		u.Output += t.Output
		u.CacheWrite += t.CacheWrite
		u.CacheRead += t.CacheRead
	}
	u.Turns = len(order)
	return u, nil
}

func (u *Usage) add(rec usageRecord, order *[]string, turns map[string]tokens, names map[string]string) {
	if ts, err := time.Parse(time.RFC3339Nano, rec.Timestamp); err == nil &&
		(u.First.IsZero() || ts.Before(u.First)) {
		u.First = ts
	}
	m := rec.Message
	if rec.Type == "assistant" && m.ID != "" && m.Usage != nil && m.Model != "<synthetic>" {
		if _, seen := turns[m.ID]; !seen {
			*order = append(*order, m.ID)
		}
		turns[m.ID] = *m.Usage
	}
	var blocks []block
	if len(m.Content) == 0 || m.Content[0] != '[' || json.Unmarshal(m.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		switch {
		case rec.Type == "assistant" && b.Type == "tool_use" && b.ID != "":
			names[b.ID] = b.Name
		case rec.Type == "user" && b.Type == "tool_result":
			name, ok := names[b.ToolUseID]
			if !ok {
				name = "?"
			}
			tr := u.Tools[name]
			tr.Calls++
			tr.Bytes += int64(len(b.Content))
			u.Tools[name] = tr
		}
	}
}

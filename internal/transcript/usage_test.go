// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package transcript

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// usageTranscript has two turns, the first written over two lines, a
// synthetic turn, a tool call with its result, a result without its call
// and a line that is not JSON.
const usageTranscript = `{"type":"user","timestamp":"2026-11-10T09:59:00.000Z","message":{"role":"user","content":"hello"}}
{"type":"assistant","timestamp":"2026-11-10T10:00:00.000Z","message":{"id":"m1","model":"a","usage":{"input_tokens":10,"output_tokens":1,"cache_creation_input_tokens":1000,"cache_read_input_tokens":10000},"content":[{"type":"text","text":"x"}]}}
{"type":"assistant","timestamp":"2026-11-10T10:00:01.000Z","message":{"id":"m1","model":"a","usage":{"input_tokens":10,"output_tokens":7,"cache_creation_input_tokens":1000,"cache_read_input_tokens":10000},"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{}}]}}
{"type":"user","timestamp":"2026-11-10T10:00:02.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"0123456789"}]}}
{"type":"user","timestamp":"2026-11-10T10:00:03.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"gone","content":"ab"}]}}
not json
{"type":"assistant","timestamp":"2026-11-10T10:01:00.000Z","message":{"id":"m2","model":"a","usage":{"input_tokens":5,"output_tokens":3,"cache_creation_input_tokens":500,"cache_read_input_tokens":20000}}}
{"type":"assistant","timestamp":"2026-11-10T10:02:00.000Z","message":{"id":"m3","model":"<synthetic>","usage":{"input_tokens":9,"output_tokens":9,"cache_creation_input_tokens":9,"cache_read_input_tokens":99999}}}
`

func TestReadUsage(t *testing.T) {
	u, err := ReadUsage(strings.NewReader(usageTranscript))
	if err != nil {
		t.Fatal(err)
	}
	want := Usage{
		First:        time.Date(2026, 11, 10, 9, 59, 0, 0, time.UTC),
		Turns:        2,
		FirstContext: 11010,
		MaxContext:   20505,
		LastContext:  20505,
		Input:        15,
		Output:       10,
		CacheWrite:   1500,
		CacheRead:    30000,
		Tools: map[string]ToolResults{
			"Bash": {Calls: 1, Bytes: int64(len(`"0123456789"`))},
			"?":    {Calls: 1, Bytes: int64(len(`"ab"`))},
		},
	}
	if !reflect.DeepEqual(u, want) {
		t.Fatalf("got  %+v\nwant %+v", u, want)
	}
}

func TestReadUsageOfAnEmptyTranscript(t *testing.T) {
	u, err := ReadUsage(strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if u.Turns != 0 || u.LastContext != 0 || len(u.Tools) != 0 {
		t.Fatalf("got %+v", u)
	}
}

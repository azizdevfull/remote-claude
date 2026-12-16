package main

import (
	"strings"
	"testing"
)

func TestReadStream(t *testing.T) {
	in := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"s1"}`,
		`{"type":"stream_event","event":{"type":"message_start"},"parent_tool_use_id":null}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./...","description":"Run tests"}}]},"parent_tool_use_id":null}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"sub"}},"parent_tool_use_id":"toolu_x"}`,
		`not json`,
		`{"type":"stream_event","event":{"type":"message_start"},"parent_tool_use_id":null}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hammasi "}},"parent_tool_use_id":null}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"tayyor."}},"parent_tool_use_id":null}`,
		`{"type":"result","result":"Hammasi tayyor.","session_id":"s1","is_error":false,"total_cost_usd":0.25,"num_turns":2}`,
	}, "\n") + "\n"

	pr := &progress{}
	res, junk := readStream(strings.NewReader(in), pr)
	if res == nil || res.Result != "Hammasi tayyor." || res.SessionID != "s1" || res.NumTurns != 2 {
		t.Fatalf("result = %+v", res)
	}
	if !strings.Contains(junk, "not json") {
		t.Errorf("junk = %q", junk)
	}
	if v, changed := pr.view(); v != "Hammasi tayyor." || !changed {
		t.Errorf("view = %q, %v", v, changed)
	}
	if _, changed := pr.view(); changed {
		t.Error("view changed twice without new events")
	}
}

func TestToolStatusInView(t *testing.T) {
	in := `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Testlarni yurgizaman."}},"parent_tool_use_id":null}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]},"parent_tool_use_id":null}
`
	pr := &progress{}
	if res, _ := readStream(strings.NewReader(in), pr); res != nil {
		t.Fatal("no result line, want nil")
	}
	if v, _ := pr.view(); v != "🔧 Bash: go test ./...\n\nTestlarni yurgizaman." {
		t.Errorf("view = %q", v)
	}
}

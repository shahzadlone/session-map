package sessionmap

import (
	"encoding/json"
	"errors"

	"github.com/shahzadlone/session-map/internal/nativeclaude"
)

func claudeProjectMessage(role string, msg threadFields) error {
	for k := range msg {
		if !nativeclaude.Field(true, k) || (role == "user" && k != "role" && k != "content") { delete(msg, k) }
	}
	if role == "assistant" {
		if msg.text("type") != "message" || msg.text("id") == "" || msg.text("model") == "" { return errors.New("unsupported assistant message envelope") }
		for _, k := range [...]string{"stop_reason", "stop_sequence"} {
			if v := msg[k]; v != nil && v[0] != '"' && string(v) != "null" { return errors.New("invalid assistant stop marker") }
		}
		// Avoid carrying opaque usage/accounting structures across profiles.
		if raw := msg["usage"]; raw != nil {
			var usage threadFields
			if json.Unmarshal(raw, &usage) != nil || usage == nil { return errors.New("invalid message usage object") }
			for k, v := range usage {
				if k != "input_tokens" && k != "output_tokens" { delete(usage, k); continue }
				var count uint64
				if v[0] < '0' || v[0] > '9' || json.Unmarshal(v, &count) != nil { return errors.New("invalid message token count") }
			}
			var err error
			msg["usage"], err = json.Marshal(usage)
			if err != nil { return err }
		}
	}
	return claudeContent(role, msg["content"], false)
}

func claudeContent(role string, raw json.RawMessage, nested bool) error {
	if len(raw) != 0 && raw[0] == '"' && role == "user" { return nil }
	var blocks []threadFields
	if len(raw) == 0 || raw[0] != '[' || json.Unmarshal(raw, &blocks) != nil { return errors.New("unsupported message content") }
	for _, b := range blocks {
		kind := b.text("type")
		// JSON is already syntactically valid. Check exact, case-sensitive
		// shape before letting the original content bytes pass through.
		text := func(k string) bool { v := b[k]; return len(v) != 0 && v[0] == '"' }
		valid := false
		switch nativeclaude.Block(role, kind, nested) {
		case 1: // text
			valid = len(b) == 2 && text("text")
		case 2: // tool_result: an optional boolean and nested text only
			n := 3
			if e := b["is_error"]; e != nil {
				if string(e) != "true" && string(e) != "false" { return errors.New("invalid tool result marker") }; n++
			}
			valid = len(b) == n && b.text("tool_use_id") != "" && claudeContent(role, b["content"], true) == nil
		case 3: // tool_use: inputs are conversation data, never executed here
			input := b["input"]
			valid = len(b) == 4 && b.text("id") != "" && b.text("name") != "" && len(input) != 0 && input[0] == '{'
		case 4: // thinking
			valid = len(b) == 3 && text("thinking") && text("signature")
		case 5: // redacted_thinking
			valid = len(b) == 2 && text("data")
		}
		if !valid { return errors.New("unsupported content block; not transferring external resources or unknown fields") }
	}
	return nil
}

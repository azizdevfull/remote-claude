// Live progress of a job in Telegram.
//
// Claude runs with --output-format stream-json --include-partial-messages.
// While it works, the bot shows the text being written and the tool in use
// as a Telegram message draft (sendMessageDraft): an ephemeral preview that
// animates in place and lasts ~30 s unless refreshed. The final answer is
// still sent as normal messages, which replace the draft.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	draftEvery   = 800 * time.Millisecond // Telegram rate-limits drafts; this is gentle
	draftRefresh = 20 * time.Second       // a draft lives ~30 s, refresh before it fades
	draftMax     = 3500                   // runes of text shown, under the 4096 cap
)

type streamEvent struct {
	Type            string          `json:"type"`
	ParentToolUseID *string         `json:"parent_tool_use_id"`
	Event           json.RawMessage `json:"event"`
	Message         struct {
		Content []struct {
			Type  string          `json:"type"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
	} `json:"message"`
}

type apiEvent struct {
	Type  string `json:"type"`
	Delta struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"delta"`
}

// progress is what the draft shows: the current tool and the text of the
// assistant message being written.
type progress struct {
	mu     sync.Mutex
	status string
	text   strings.Builder
	dirty  bool
}

func (p *progress) set(f func()) {
	p.mu.Lock()
	f()
	p.dirty = true
	p.mu.Unlock()
}

// view returns the draft text and whether it changed since the last call.
func (p *progress) view() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	changed := p.dirty
	p.dirty = false
	body := tail(p.text.String(), draftMax)
	if p.status == "" {
		return body, changed
	}
	if body == "" {
		return p.status, changed
	}
	return p.status + "\n\n" + body, changed
}

// readStream consumes Claude's stream-json output, feeds pr, and returns the
// final result line. Lines it cannot parse are kept for error reports.
func readStream(r io.Reader, pr *progress) (res *claudeResult, junk string) {
	br := bufio.NewReaderSize(r, 1<<20)
	var other strings.Builder
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			var ev streamEvent
			if json.Unmarshal(line, &ev) != nil {
				other.Write(line)
			} else if ev.ParentToolUseID == nil || *ev.ParentToolUseID == "" { // skip subagents' events
				switch ev.Type {
				case "result":
					var cr claudeResult
					if json.Unmarshal(line, &cr) == nil {
						res = &cr
					}
				case "stream_event":
					var ae apiEvent
					json.Unmarshal(ev.Event, &ae)
					switch {
					case ae.Type == "message_start":
						pr.set(func() { pr.text.Reset() })
					case ae.Type == "content_block_delta" && ae.Delta.Type == "text_delta":
						pr.set(func() { pr.text.WriteString(ae.Delta.Text); pr.status = "" })
					}
				case "assistant":
					for _, c := range ev.Message.Content {
						if c.Type == "tool_use" {
							s := toolStatus(c.Name, c.Input)
							pr.set(func() { pr.status = s })
						}
					}
				}
			}
		}
		if err != nil {
			return res, tail(other.String(), 3000)
		}
	}
}

func toolStatus(name string, input json.RawMessage) string {
	var in map[string]any
	json.Unmarshal(input, &in)
	detail := ""
	for _, k := range []string{"command", "file_path", "pattern", "url", "description", "prompt"} {
		if s, ok := in[k].(string); ok && s != "" {
			detail = s
			break
		}
	}
	detail = strings.ReplaceAll(truncate(detail, 120), "\n", " ")
	if detail == "" {
		return "🔧 " + name
	}
	return "🔧 " + name + ": " + detail
}

// showProgress keeps the draft (or, if drafts fail, "typing…") up to date
// until stop closes, then closes done. Requests use ctx, not the job's
// context: a draft cancelled mid-flight may still reach Telegram and land
// after the final answer, leaving a stale draft on screen. Waiting for done
// before sending the answer keeps the order. It pauses while a permission
// prompt waits in the chat, so the draft does not cover the buttons.
func showProgress(ctx context.Context, stop <-chan struct{}, done chan<- struct{}, b *bot.Bot, chat int64, draftID int, pr *progress) {
	defer close(done)
	useDraft := cfg.Stream
	var last time.Time
	t := time.NewTicker(draftEvery)
	defer t.Stop()
	for {
		if useDraft {
			text, changed := pr.view()
			if pendingFor(chat) == nil && (changed || time.Since(last) > draftRefresh) {
				_, err := b.SendMessageDraft(ctx, &bot.SendMessageDraftParams{
					ChatID: chat, DraftID: strconv.Itoa(draftID), Text: text, CanStop: true,
				})
				if err != nil && ctx.Err() == nil {
					log.Printf("sendMessageDraft (falling back to typing): %v", err)
					useDraft = false
				}
				last = time.Now()
			}
		} else if time.Since(last) > 4*time.Second {
			b.SendChatAction(ctx, &bot.SendChatActionParams{ChatID: chat, Action: models.ChatActionTyping})
			last = time.Now()
		}
		select {
		case <-stop:
			return
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func newDraftID() int { return rand.IntN(1<<31-2) + 1 }

// handleStop answers the draft's stop button like /stop.
func handleStop(ctx context.Context, b *bot.Bot, s *models.MessageGenerationStopped) {
	mu.Lock()
	c, chat, id := cancel, jobChat, jobDraft
	mu.Unlock()
	if c == nil || s.Chat.ID != chat || s.DraftID != id {
		return
	}
	c()
	send(ctx, b, chat, "⛔ To'xtatildi.")
}

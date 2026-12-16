// Live progress of a job in Telegram.
//
// Claude runs with --output-format stream-json --include-partial-messages.
// When a job starts the bot sends one "working" message and keeps editing it
// with the tool in use and the text being written. When the job ends that
// message becomes the answer; after a long job it is replaced by a new
// message instead, because edits do not notify the user.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	editEvery  = 1200 * time.Millisecond // Telegram allows about one edit a second per chat
	liveMax    = 3500                    // runes of text shown, under the 4096 cap
	notifyFrom = 20 * time.Second        // answers to longer jobs come as a new message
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

// progress is what the live message shows: the current tool and the text of the
// assistant message being written.
type progress struct {
	mu     sync.Mutex
	msgID  int // the live message, 0 if it could not be sent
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

// view returns the live text and whether it changed since the last call.
func (p *progress) view() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	changed := p.dirty
	p.dirty = false
	body := tail(p.text.String(), liveMax)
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

const liveStart = "⏳ Ishlayapman…"

// showProgress sends the live message and edits it until stop closes, then
// closes done. Requests use ctx, not the job's context, so an edit is never
// cut off half way. If the live message cannot be sent it shows "typing…".
func showProgress(ctx context.Context, stop <-chan struct{}, done chan<- struct{}, b *bot.Bot, chat int64, pr *progress) {
	defer close(done)
	if cfg.Stream {
		if m, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chat, Text: liveStart}); err == nil {
			pr.mu.Lock()
			pr.msgID = m.ID
			pr.mu.Unlock()
		} else {
			log.Printf("live message: %v", err)
		}
	}
	pr.mu.Lock()
	id := pr.msgID
	pr.mu.Unlock()

	var lastTyping, next time.Time
	t := time.NewTicker(300 * time.Millisecond)
	defer t.Stop()
	for {
		if time.Since(lastTyping) > 4*time.Second {
			b.SendChatAction(ctx, &bot.SendChatActionParams{ChatID: chat, Action: models.ChatActionTyping})
			lastTyping = time.Now()
		}
		if id != 0 && time.Now().After(next) {
			if text, changed := pr.view(); changed && text != "" {
				_, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: chat, MessageID: id, Text: text,
					LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: bot.True()}})
				next = time.Now().Add(editEvery)
				var tm *bot.TooManyRequestsError
				if errors.As(err, &tm) {
					next = time.Now().Add(time.Duration(tm.RetryAfter) * time.Second)
				}
			}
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

// replaceLive puts text in the live message, or sends it if there is none.
func replaceLive(ctx context.Context, b *bot.Bot, chat int64, id int, text string) {
	if id != 0 {
		if _, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: chat, MessageID: id, Text: text}); err == nil {
			return
		}
	}
	send(ctx, b, chat, text)
}

func deleteLive(ctx context.Context, b *bot.Bot, chat int64, id int) {
	if id != 0 {
		b.DeleteMessage(ctx, &bot.DeleteMessageParams{ChatID: chat, MessageID: id})
	}
}

// finishLive turns the live message into the answer. After a long job, or
// for an answer too long for one message, it removes the live message and
// sends the answer anew so the user gets a notification.
func finishLive(ctx context.Context, b *bot.Bot, chat int64, id int, took time.Duration, md, footer string) {
	if id == 0 || took >= notifyFrom || len([]rune(md)) > 12000 {
		deleteLive(ctx, b, chat, id)
		sendLong(ctx, b, chat, md, footer)
		return
	}
	chunks := splitMarkdown(md, 3500)
	chunks[len(chunks)-1] += "\n\n*" + footer + "*"
	if !editMD(ctx, b, chat, id, chunks[0]) {
		deleteLive(ctx, b, chat, id)
		sendMD(ctx, b, chat, chunks[0])
	}
	for _, c := range chunks[1:] {
		sendMD(ctx, b, chat, c)
	}
}

// editMD edits a message to Markdown rendered as HTML, falling back to plain text.
func editMD(ctx context.Context, b *bot.Bot, chat int64, id int, md string) bool {
	p := &bot.EditMessageTextParams{ChatID: chat, MessageID: id, Text: mdToHTML(md), ParseMode: models.ParseModeHTML,
		LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: bot.True()}}
	if _, err := b.EditMessageText(ctx, p); err == nil {
		return true
	} else {
		log.Printf("edit html (falling back to plain): %v", err)
	}
	p.Text, p.ParseMode = md, ""
	_, err := b.EditMessageText(ctx, p)
	return err == nil
}

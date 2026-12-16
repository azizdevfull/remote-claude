// Permission prompts and Claude's questions, answered from Telegram.
//
// Each bot job runs `claude -p --permission-prompt-tool mcp__tgbot__permission_prompt`
// with this binary as the tgbot MCP server. When Claude needs a tool that
// ALLOWED_TOOLS does not cover, or asks the user a question (AskUserQuestion),
// Claude Code calls permission_prompt; the MCP process forwards the request to
// the bot over the notify socket and blocks until the user taps a button.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const jobEnv = "CLAUDE_TG_BOT_JOB" // set only in the MCP server of a bot job

type permReq struct {
	Token    string          `json:"token"`
	ToolName string          `json:"tool_name"`
	Input    json.RawMessage `json:"input"`
}

// permResult is what Claude Code expects back from a permission prompt tool.
type permResult struct {
	Behavior     string         `json:"behavior"` // allow | deny
	UpdatedInput map[string]any `json:"updatedInput,omitempty"`
	Message      string         `json:"message,omitempty"`
}

type askOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

type askQuestion struct {
	Question    string      `json:"question"`
	Header      string      `json:"header"`
	Options     []askOption `json:"options"`
	MultiSelect bool        `json:"multiSelect"`
}

// prompt is one request waiting for the user.
type prompt struct {
	id      string
	chat    int64
	msgID   int
	input   map[string]any
	ask     []askQuestion // nil for a permission prompt
	qi      int           // current question
	picked  map[int]bool  // multi-select picks for the current question
	answers map[string]string
	done    chan permResult
}

var (
	pmu     sync.Mutex
	prompts = map[string]*prompt{}

	// current job, guarded by mu
	jobToken string
	jobChat  int64
	jobCtx   context.Context
	jobDraft int
)

func newToken(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// mcpConfig makes the bot's own binary the tgbot MCP server of a job.
func mcpConfig(exe, token string) string {
	c := map[string]any{"mcpServers": map[string]any{"tgbot": map[string]any{
		"type":    "stdio",
		"command": exe,
		"args":    []string{"mcp"},
		"env":     map[string]string{jobEnv: token, "NOTIFY_SOCKET": socketPath()},
	}}}
	data, _ := json.Marshal(c)
	return string(data)
}

// askPermission blocks until the user answers in Telegram or the job ends.
func askPermission(ctx context.Context, b *bot.Bot, req permReq) permResult {
	mu.Lock()
	ok := running && req.Token != "" && req.Token == jobToken
	chat, jctx := jobChat, jobCtx
	mu.Unlock()
	if !ok {
		return permResult{Behavior: "deny", Message: "No bot job is waiting for this request."}
	}

	var input map[string]any
	json.Unmarshal(req.Input, &input)
	p := &prompt{id: newToken(4), chat: chat, input: input, done: make(chan permResult, 1)}

	if req.ToolName == "AskUserQuestion" {
		var q struct {
			Questions []askQuestion `json:"questions"`
		}
		json.Unmarshal(req.Input, &q)
		if len(q.Questions) == 0 {
			return permResult{Behavior: "deny", Message: "No questions given."}
		}
		p.ask, p.answers = q.Questions, map[string]string{}
	}

	pmu.Lock()
	prompts[p.id] = p
	pmu.Unlock()
	defer func() {
		pmu.Lock()
		delete(prompts, p.id)
		pmu.Unlock()
	}()

	var text string
	var kb models.ReplyMarkup
	if p.ask != nil {
		text, kb = p.questionView()
	} else {
		text, kb = permView(req.ToolName, input), p.permKeyboard()
	}
	m, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chat, Text: text, ParseMode: models.ParseModeHTML, ReplyMarkup: kb})
	if err != nil {
		log.Printf("permission prompt: %v", err)
		return permResult{Behavior: "deny", Message: "Could not reach the user on Telegram."}
	}
	pmu.Lock()
	p.msgID = m.ID
	pmu.Unlock()

	select {
	case r := <-p.done:
		return r
	case <-jctx.Done():
		closePrompt(context.Background(), b, p, "⛔ Vazifa tugadi, javob kerak emas.")
		return permResult{Behavior: "deny", Message: "The task was stopped."}
	}
}

func permView(tool string, in map[string]any) string {
	var sb strings.Builder
	sb.WriteString("🔐 <b>Ruxsat so'rayapti:</b> <code>" + escapeHTML(tool) + "</code>\n")
	if d, _ := in["description"].(string); d != "" {
		sb.WriteString(escapeHTML(d) + "\n")
	}
	var body string
	switch {
	case in["command"] != nil:
		body, _ = in["command"].(string)
	case in["file_path"] != nil:
		body, _ = in["file_path"].(string)
	case in["url"] != nil:
		body, _ = in["url"].(string)
	default:
		data, _ := json.MarshalIndent(in, "", "  ")
		body = string(data)
	}
	sb.WriteString("<pre>" + escapeHTML(truncate(body, 2500)) + "</pre>")
	sb.WriteString("\nRad etib izoh berish uchun shunchaki matn yozing.")
	return sb.String()
}

func (p *prompt) permKeyboard() models.ReplyMarkup {
	return &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
		{Text: "✅ Ruxsat", CallbackData: p.id + ":allow"},
		{Text: "❌ Rad", CallbackData: p.id + ":deny"},
	}}}
}

// questionView renders the current question with one button per option.
// Caller holds pmu or owns p exclusively.
func (p *prompt) questionView() (string, models.ReplyMarkup) {
	q := p.ask[p.qi]
	var sb strings.Builder
	sb.WriteString("❓ ")
	if len(p.ask) > 1 {
		sb.WriteString(fmt.Sprintf("(%d/%d) ", p.qi+1, len(p.ask)))
	}
	if q.Header != "" {
		sb.WriteString("<b>" + escapeHTML(q.Header) + "</b>\n")
	}
	sb.WriteString(escapeHTML(q.Question) + "\n")
	var rows [][]models.InlineKeyboardButton
	for i, o := range q.Options {
		sb.WriteString(fmt.Sprintf("\n<b>%d.</b> %s", i+1, escapeHTML(o.Label)))
		if o.Description != "" {
			sb.WriteString(" — " + escapeHTML(o.Description))
		}
		label := fmt.Sprintf("%d. %s", i+1, o.Label)
		if p.picked[i] {
			label = "☑️ " + label
		}
		rows = append(rows, []models.InlineKeyboardButton{{Text: truncate(label, 60), CallbackData: p.id + ":" + strconv.Itoa(i)}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: "✍️ Boshqa (o'zim yozaman)", CallbackData: p.id + ":other"}})
	if q.MultiSelect {
		sb.WriteString("\n\nBir nechtasini tanlab, «Tayyor» ni bosing.")
		rows = append(rows, []models.InlineKeyboardButton{{Text: "✔️ Tayyor", CallbackData: p.id + ":ok"}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: "❌ Bekor qilish", CallbackData: p.id + ":deny"}})
	return sb.String(), &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// handleCallback applies a button press from an allowed user.
func handleCallback(ctx context.Context, b *bot.Bot, cq *models.CallbackQuery) {
	b.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{CallbackQueryID: cq.ID})
	id, choice, _ := strings.Cut(cq.Data, ":")

	pmu.Lock()
	p := prompts[id]
	pmu.Unlock()
	if p == nil {
		if m := cq.Message.Message; m != nil {
			b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{ChatID: m.Chat.ID, MessageID: m.ID})
		}
		return
	}
	answerPrompt(ctx, b, p, choice, "")
}

// answerPrompt moves p forward with a button choice or, when choice is
// empty, with text the user typed.
func answerPrompt(ctx context.Context, b *bot.Bot, p *prompt, choice, text string) {
	pmu.Lock()
	defer pmu.Unlock()
	if prompts[p.id] == nil {
		return // already answered
	}

	if choice == "deny" || (p.ask == nil && text != "") {
		msg := "The user denied this in Telegram."
		shown := "❌ Rad etildi."
		if text != "" {
			msg = "The user denied this in Telegram and said: " + text
			shown = "❌ Rad etildi: " + text
		}
		p.finish(ctx, b, permResult{Behavior: "deny", Message: msg}, shown)
		return
	}
	if p.ask == nil {
		if choice == "allow" {
			p.finish(ctx, b, permResult{Behavior: "allow", UpdatedInput: p.input}, "✅ Ruxsat berildi.")
		}
		return
	}

	q := p.ask[p.qi]
	var labels []string
	for i, o := range q.Options {
		if p.picked[i] {
			labels = append(labels, o.Label)
		}
	}
	var answer string
	switch {
	case text != "":
		answer = strings.Join(append(labels, text), ", ")
	case choice == "other":
		hint := "✍️ Javobingizni yozing:"
		if len(labels) > 0 {
			hint = "✍️ Tanlanganlar: " + strings.Join(labels, ", ") + "\nQo'shimcha javobingizni yozing:"
		}
		b.SendMessage(ctx, &bot.SendMessageParams{ChatID: p.chat, Text: hint,
			ReplyMarkup: &models.ForceReply{ForceReply: true, InputFieldPlaceholder: truncate(q.Question, 60)}})
		return
	case choice == "ok":
		if len(labels) == 0 {
			return
		}
		answer = strings.Join(labels, ", ")
	default:
		i, err := strconv.Atoi(choice)
		if err != nil || i < 0 || i >= len(q.Options) {
			return
		}
		if q.MultiSelect {
			if p.picked == nil {
				p.picked = map[int]bool{}
			}
			p.picked[i] = !p.picked[i]
			view, kb := p.questionView()
			b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: p.chat, MessageID: p.msgID, Text: view, ParseMode: models.ParseModeHTML, ReplyMarkup: kb})
			return
		}
		answer = q.Options[i].Label
	}

	p.answers[q.Question] = answer
	b.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: p.chat, MessageID: p.msgID,
		Text: "❓ " + escapeHTML(q.Question) + "\n\n👉 <b>" + escapeHTML(answer) + "</b>", ParseMode: models.ParseModeHTML})

	if p.qi+1 < len(p.ask) {
		p.qi, p.picked = p.qi+1, nil
		view, kb := p.questionView()
		if m, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: p.chat, Text: view, ParseMode: models.ParseModeHTML, ReplyMarkup: kb}); err == nil {
			p.msgID = m.ID
		}
		return
	}
	in := map[string]any{}
	for k, v := range p.input {
		in[k] = v
	}
	in["answers"] = p.answers
	delete(prompts, p.id)
	p.done <- permResult{Behavior: "allow", UpdatedInput: in}
}

// finish replaces the buttons with the outcome. Caller holds pmu.
func (p *prompt) finish(ctx context.Context, b *bot.Bot, r permResult, shown string) {
	delete(prompts, p.id)
	b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{ChatID: p.chat, MessageID: p.msgID})
	send(ctx, b, p.chat, shown)
	p.done <- r
}

func closePrompt(ctx context.Context, b *bot.Bot, p *prompt, shown string) {
	pmu.Lock()
	defer pmu.Unlock()
	if prompts[p.id] == nil {
		return
	}
	delete(prompts, p.id)
	b.EditMessageReplyMarkup(ctx, &bot.EditMessageReplyMarkupParams{ChatID: p.chat, MessageID: p.msgID})
	send(ctx, b, p.chat, shown)
}

// pendingFor returns the oldest open prompt in chat, if any, so typed text
// can answer it.
func pendingFor(chat int64) *prompt {
	pmu.Lock()
	defer pmu.Unlock()
	var best *prompt
	for _, p := range prompts {
		if p.chat == chat && p.msgID != 0 && (best == nil || p.msgID < best.msgID) {
			best = p
		}
	}
	return best
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

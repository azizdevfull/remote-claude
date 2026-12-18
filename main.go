// claude-tg-bot: drive Claude Code on this machine from Telegram.
// Only ALLOWED_USER_IDS are served; every other update is ignored silently.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type config struct {
	Token        string
	AllowedUsers map[int64]bool
	ProjectDir   string
	RootDir      string // /cd may only move inside this directory
	ClaudeBin    string
	AllowedTools string
	BlockedTools string
	PermMode     string
	Timeout      time.Duration
	StateFile    string
	Stream       bool // live message while Claude works
}

type userState struct {
	SessionID  string `json:"session_id"`
	ProjectDir string `json:"project_dir"`
}

// state per Telegram user; one Claude job runs at a time across all users,
// so two sessions never edit the same files at once.
type state map[int64]*userState

type claudeResult struct {
	Result    string  `json:"result"`
	SessionID string  `json:"session_id"`
	IsError   bool    `json:"is_error"`
	CostUSD   float64 `json:"total_cost_usd"`
	NumTurns  int     `json:"num_turns"`
}

var (
	cfg     config
	mu      sync.Mutex // guards st, running, runner, cancel
	st      = state{}
	running bool
	runner  int64 // user whose job is running
	cancel  context.CancelFunc
	started = time.Now()
)

func main() {
	base, _ := os.Executable()
	loadEnv(filepath.Join(filepath.Dir(base), ".env"))
	loadEnv(".env")
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		runMCP()
		return
	}
	cfg = readConfig()
	loadState()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	b, err := bot.New(cfg.Token, bot.WithDefaultHandler(handle))
	if err != nil {
		log.Fatalf("bot: %v", err)
	}
	if _, err := b.SetMyCommands(ctx, &bot.SetMyCommandsParams{Commands: commands}); err != nil {
		log.Printf("setMyCommands: %v", err)
	}
	go serveNotify(ctx, b)
	log.Printf("started; users=%d", len(cfg.AllowedUsers))
	for id := range cfg.AllowedUsers {
		mu.Lock()
		d := user(id).ProjectDir
		mu.Unlock()
		b.SendMessage(ctx, &bot.SendMessageParams{ChatID: id,
			Text: "🟢 Bot ishga tushdi.\nLoyiha: " + d})
	}
	b.Start(ctx)
}

func handle(ctx context.Context, b *bot.Bot, u *models.Update) {
	if cq := u.CallbackQuery; cq != nil {
		if cfg.AllowedUsers[cq.From.ID] {
			handleCallback(ctx, b, cq)
		}
		return
	}
	m := u.Message
	if m == nil || m.From == nil || !cfg.AllowedUsers[m.From.ID] || m.Text == "" {
		return
	}
	uid := m.From.ID
	chat := m.Chat.ID
	text := strings.TrimSpace(m.Text)
	cmd, arg, _ := strings.Cut(text, " ")
	arg = strings.TrimSpace(arg)

	switch strings.SplitN(cmd, "@", 2)[0] {
	case "/start", "/help":
		send(ctx, b, chat, helpText())
	case "/new":
		mu.Lock()
		user(uid).SessionID = ""
		saveState()
		mu.Unlock()
		send(ctx, b, chat, "🆕 Yangi sessiya. Keyingi xabar toza kontekstda boshlanadi.")
	case "/stop":
		mu.Lock()
		c, who := cancel, runner
		mu.Unlock()
		if c == nil {
			send(ctx, b, chat, "Hech narsa ishlamayapti.")
			return
		}
		if who != uid {
			send(ctx, b, chat, "Bu boshqa foydalanuvchining vazifasi, uni faqat o'zi to'xtata oladi.")
			return
		}
		c()
		send(ctx, b, chat, "⛔ To'xtatildi.")
	case "/status":
		mu.Lock()
		u := user(uid)
		busy := "yo'q"
		if running {
			busy = "ha (siz)"
			if runner != uid {
				busy = fmt.Sprintf("ha (user %d)", runner)
			}
		}
		s := fmt.Sprintf("Uptime: %s\nLoyiha: %s\nSessiya: %s\nIshlayapti: %s",
			time.Since(started).Round(time.Second), u.ProjectDir, orNone(u.SessionID), busy)
		mu.Unlock()
		send(ctx, b, chat, s)
	case "/pwd":
		mu.Lock()
		d := user(uid).ProjectDir
		mu.Unlock()
		send(ctx, b, chat, d)
	case "/ls":
		send(ctx, b, chat, listDirs())
	case "/cd":
		send(ctx, b, chat, changeDir(uid, arg))
	case "/diff":
		mu.Lock()
		d := user(uid).ProjectDir
		mu.Unlock()
		out, _ := runIn(d, "git", "diff", "--stat")
		send(ctx, b, chat, "git diff --stat:\n"+orNone(out))
	case "/pc":
		mu.Lock()
		u := *user(uid)
		mu.Unlock()
		if u.SessionID == "" {
			send(ctx, b, chat, "Hali sessiya yo'q. Avval prompt yubor.")
			return
		}
		cmd := fmt.Sprintf("cd %s && claude --resume %s", shellQuote(u.ProjectDir), u.SessionID)
		sendHTML(ctx, b, chat, "Kompyuterda shu sessiyani davom ettirish:\n<pre>"+escapeHTML(cmd)+"</pre>"+
			"\nBot sessiyalari <code>/resume</code> ro'yxatida chiqmaydi, ID bilan ochiladi.\n"+
			"Ikkala tomondan bir vaqtda yozma.")
	case "/attach":
		if !reUUID.MatchString(arg) {
			send(ctx, b, chat, "Foydalanish: /attach <session-id>\nID'ni kompyuterda Claude ichida /status bilan ko'rasan.")
			return
		}
		mu.Lock()
		if running && runner == uid {
			mu.Unlock()
			send(ctx, b, chat, "Vazifa ishlayapti, avval tugashini kut yoki /stop.")
			return
		}
		u := user(uid)
		u.SessionID = strings.ToLower(arg)
		saveState()
		d := u.ProjectDir
		mu.Unlock()
		send(ctx, b, chat, "🔗 Ulandi: "+arg+"\nLoyiha: "+d+"\n(Sessiya shu loyihaniki bo'lishi kerak, bo'lmasa /cd qil.)")
	default:
		if strings.HasPrefix(text, "/") {
			send(ctx, b, chat, "Noma'lum buyruq. /help")
			return
		}
		if p := pendingFor(chat); p != nil {
			answerPrompt(ctx, b, p, "", text)
			return
		}
		go ask(ctx, b, uid, chat, text)
	}
}

// commands is the menu Telegram shows on "/" and the body of /help.
var commands = []models.BotCommand{
	{Command: "new", Description: "yangi sessiya"},
	{Command: "stop", Description: "ishlayotganini to'xtatish"},
	{Command: "status", Description: "holat"},
	{Command: "pwd", Description: "joriy loyiha"},
	{Command: "ls", Description: "loyihalar ro'yxati"},
	{Command: "cd", Description: "loyihani almashtirish: /cd <nom|yo'l>"},
	{Command: "diff", Description: "git diff --stat"},
	{Command: "pc", Description: "shu sessiyani kompyuterda ochish buyrug'i"},
	{Command: "attach", Description: "kompyuterdagi sessiyaga ulanish: /attach <id>"},
	{Command: "help", Description: "yordam"},
}

func helpText() string {
	var sb strings.Builder
	sb.WriteString("Prompt yoz — Claude loyihada bajaradi.\n")
	for _, c := range commands {
		sb.WriteString("\n/" + c.Command + " — " + c.Description)
	}
	return sb.String()
}

func ask(ctx context.Context, b *bot.Bot, uid, chat int64, prompt string) {
	mu.Lock()
	if running {
		mu.Unlock()
		send(ctx, b, chat, "⏳ Oldingi vazifa hali ishlayapti. Kut yoki /stop.")
		return
	}
	running, runner = true, uid
	jctx, c := context.WithTimeout(ctx, cfg.Timeout)
	cancel = c
	token := newToken(16)
	jobToken, jobChat, jobCtx = token, chat, jctx
	u := user(uid)
	dir, sid := u.ProjectDir, u.SessionID
	mu.Unlock()

	defer func() {
		c()
		mu.Lock()
		running, runner, cancel = false, 0, nil
		jobToken, jobChat, jobCtx = "", 0, nil
		mu.Unlock()
	}()

	pr := &progress{}
	stopCh, shown := make(chan struct{}), make(chan struct{})
	var stopOnce sync.Once
	stopShow := func() { stopOnce.Do(func() { close(stopCh) }); <-shown }
	defer stopShow()
	go func() { // a /stop or timeout ends the preview too
		select {
		case <-jctx.Done():
			stopOnce.Do(func() { close(stopCh) })
		case <-stopCh:
		}
	}()
	go showProgress(ctx, stopCh, shown, b, chat, pr)

	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--permission-mode", cfg.PermMode}
	args = append(args, "--append-system-prompt", telegramHint)
	// sending a file to the user's own chat needs no extra approval
	allowed := "mcp__tgbot__telegram_send_file"
	if cfg.AllowedTools != "" {
		allowed = cfg.AllowedTools + "," + allowed
	}
	args = append(args, "--allowedTools", allowed)
	if cfg.BlockedTools != "" {
		args = append(args, "--disallowedTools", cfg.BlockedTools)
	}
	if exe, err := os.Executable(); err == nil {
		args = append(args, "--mcp-config", mcpConfig(exe, token),
			"--permission-prompt-tool", "mcp__tgbot__permission_prompt")
	}
	if sid != "" {
		args = append(args, "--resume", sid)
	}

	cmd := exec.CommandContext(jctx, cfg.ClaudeBin, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(prompt) // prompt via stdin: never parsed as a flag
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	failStart := func(err error) {
		stopShow()
		pr.mu.Lock()
		live := pr.msgID
		pr.mu.Unlock()
		replaceLive(ctx, b, chat, live, "❌ Xato: "+err.Error())
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		failStart(err)
		return
	}

	start := time.Now()
	if err := cmd.Start(); err != nil {
		failStart(err)
		return
	}
	res, junk := readStream(stdout, pr)
	err = cmd.Wait()
	took := time.Since(start).Round(time.Second)
	stopShow()
	pr.mu.Lock()
	live := pr.msgID
	pr.mu.Unlock()

	if jctx.Err() == context.DeadlineExceeded {
		replaceLive(ctx, b, chat, live, fmt.Sprintf("⌛ Vaqt tugadi (%s).", cfg.Timeout))
		return
	}
	if jctx.Err() == context.Canceled {
		deleteLive(ctx, b, chat, live) // /stop already replied
		return
	}

	if res == nil {
		msg := strings.TrimSpace(stderr.String() + "\n" + junk)
		if err != nil {
			msg = err.Error() + "\n" + msg
		}
		replaceLive(ctx, b, chat, live, "❌ Xato:\n"+tail(msg, 3000))
		return
	}
	r := *res

	if r.SessionID != "" {
		mu.Lock()
		if u := user(uid); u.ProjectDir == dir { // don't attach a session to a project switched mid-run
			u.SessionID = r.SessionID
			saveState()
		}
		mu.Unlock()
	}

	head := "✅"
	if r.IsError {
		head = "⚠️"
	}
	footer := fmt.Sprintf("— %s · %d turn · $%.3f", took, r.NumTurns, r.CostUSD)
	finishLive(ctx, b, chat, live, took, head+" "+strings.TrimSpace(r.Result), footer)
}

// telegramHint steers Claude's answers toward what Telegram can render.
const telegramHint = "Your final answer is shown in a Telegram chat on a phone. " +
	"Keep it short. Use only simple Markdown: **bold**, *italic*, `inline code`, " +
	"fenced code blocks, and '-' bullet lists. Never use tables or nested lists. " +
	"Reply in the language the user writes in. " +
	"To give the user a file (a log, an image, a build), send it with the telegram_send_file tool."

var reUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func shellQuote(s string) string {
	if regexp.MustCompile(`^[A-Za-z0-9_./~-]+$`).MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ---------- telegram helpers ----------

func send(ctx context.Context, b *bot.Bot, chat int64, text string) {
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chat, Text: text}); err != nil {
		log.Printf("send: %v", err)
	}
}

func sendHTML(ctx context.Context, b *bot.Bot, chat int64, html string) {
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chat, Text: html, ParseMode: models.ParseModeHTML}); err != nil {
		log.Printf("send html: %v", err)
	}
}

// sendMD sends Markdown as Telegram HTML; if Telegram rejects the HTML,
// it resends the same piece as plain text so the answer is never lost.
func sendMD(ctx context.Context, b *bot.Bot, chat int64, md string) {
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:             chat,
		Text:               mdToHTML(md),
		ParseMode:          models.ParseModeHTML,
		LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: bot.True()},
	})
	if err != nil {
		log.Printf("send html (falling back to plain): %v", err)
		send(ctx, b, chat, md)
	}
}

// Telegram caps a message at 4096 chars. Answers are split on line
// boundaries (HTML tags add length, so pieces stay well under the cap);
// very long answers go as a .md file.
func sendLong(ctx context.Context, b *bot.Bot, chat int64, md, footer string) {
	footerMD := "\n\n*" + footer + "*"
	if n := len([]rune(md)); n <= 12000 {
		chunks := splitMarkdown(md, 3500)
		chunks[len(chunks)-1] += footerMD
		for _, c := range chunks {
			sendMD(ctx, b, chat, c)
		}
		return
	}
	_, err := b.SendDocument(ctx, &bot.SendDocumentParams{
		ChatID:   chat,
		Document: &models.InputFileUpload{Filename: "javob.md", Data: strings.NewReader(md)},
		Caption:  "Javob uzun, fayl qilib yubordim.\n" + footer,
	})
	if err != nil {
		log.Printf("sendDocument: %v", err)
	}
}

// ---------- project dirs ----------

func listDirs() string {
	entries, err := os.ReadDir(cfg.RootDir)
	if err != nil {
		return err.Error()
	}
	var sb strings.Builder
	sb.WriteString(cfg.RootDir + ":\n")
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			sb.WriteString("• " + e.Name() + "\n")
		}
	}
	return sb.String()
}

func changeDir(uid int64, arg string) string {
	if arg == "" {
		return "Foydalanish: /cd <nom yoki yo'l>"
	}
	p := arg
	if !filepath.IsAbs(p) {
		p = filepath.Join(cfg.RootDir, p)
	}
	p, err := insideRoot(p)
	if err != nil {
		return "Bo'lmadi: " + arg + " (" + err.Error() + ")"
	}
	mu.Lock()
	defer mu.Unlock()
	if running {
		return "Vazifa ishlayapti, avval tugashini kut yoki /stop."
	}
	u := user(uid)
	u.ProjectDir, u.SessionID = p, ""
	saveState()
	return "📁 " + p + "\n(yangi sessiya)"
}

func runIn(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// ---------- config & state ----------

func readConfig() config {
	home, _ := os.UserHomeDir()
	c := config{
		Token:        os.Getenv("TELEGRAM_TOKEN"),
		ProjectDir:   env("PROJECT_DIR", filepath.Join(home, "personal")),
		RootDir:      env("ROOT_DIR", filepath.Join(home, "personal")),
		ClaudeBin:    env("CLAUDE_BIN", filepath.Join(home, ".local/bin/claude")),
		AllowedTools: env("ALLOWED_TOOLS", ""),
		BlockedTools: env("BLOCKED_TOOLS", ""),
		PermMode:     env("PERMISSION_MODE", "acceptEdits"),
		StateFile:    env("STATE_FILE", filepath.Join(home, ".config/claude-tg-bot/state.json")),
		Stream:       env("STREAM", "true") != "false",
	}
	if c.Token == "" {
		log.Fatal("TELEGRAM_TOKEN is not set")
	}
	c.AllowedUsers = map[int64]bool{}
	ids := env("ALLOWED_USER_IDS", os.Getenv("ALLOWED_USER_ID")) // old single-id name still works
	for _, f := range strings.FieldsFunc(ids, func(r rune) bool { return r == ',' || r == ' ' }) {
		id, err := strconv.ParseInt(f, 10, 64)
		if err != nil || id == 0 {
			log.Fatalf("ALLOWED_USER_IDS: invalid id %q", f)
		}
		c.AllowedUsers[id] = true
	}
	if len(c.AllowedUsers) == 0 {
		log.Fatal("ALLOWED_USER_IDS is not set")
	}
	mins, err := strconv.Atoi(env("TIMEOUT_MINUTES", "30"))
	if err != nil || mins <= 0 {
		mins = 30
	}
	c.Timeout = time.Duration(mins) * time.Minute
	if r, err := filepath.EvalSymlinks(c.RootDir); err == nil {
		c.RootDir = r
	}
	return c
}

func loadState() {
	if data, err := os.ReadFile(cfg.StateFile); err == nil {
		var s state
		if json.Unmarshal(data, &s) == nil {
			for id, u := range s {
				if cfg.AllowedUsers[id] && u != nil && u.ProjectDir != "" {
					st[id] = u
				}
			}
		}
	}
}

// user returns the state of uid, creating it on first use. Caller holds mu.
func user(uid int64) *userState {
	u, ok := st[uid]
	if !ok {
		u = &userState{ProjectDir: cfg.ProjectDir}
		st[uid] = u
	}
	return u
}

// caller holds mu
func saveState() {
	os.MkdirAll(filepath.Dir(cfg.StateFile), 0o700)
	data, _ := json.MarshalIndent(st, "", "  ")
	if err := os.WriteFile(cfg.StateFile, data, 0o600); err != nil {
		log.Printf("save state: %v", err)
	}
}

// loadEnv reads KEY=VALUE lines; real environment variables win.
func loadEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if _, exists := os.LookupEnv(k); !exists {
			os.Setenv(k, v)
		}
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func orNone(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func tail(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n:])
}

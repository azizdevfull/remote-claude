// Hand-off from a Claude Code session on this computer to Telegram.
//
// `claude-tg-bot mcp` is a stdio MCP server that Claude Code starts. Its one
// tool, telegram_notify, posts the message with the caller's session id and
// working directory to the running bot over a local unix socket. The bot sends
// the message to the notify user and attaches that session, so the next
// Telegram message continues the same conversation.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type notifyReq struct {
	Text       string `json:"text"`
	SessionID  string `json:"session_id"`
	ProjectDir string `json:"project_dir"`
}

// fileReq asks the bot to send a local file. Token is set only by the MCP
// server of a bot job: then the file goes to that job's chat.
type fileReq struct {
	Path    string `json:"path"`
	Caption string `json:"caption"`
	Token   string `json:"token,omitempty"`
}

const maxUpload = 50 << 20 // Telegram Bot API limit for uploads

type notifyResp struct {
	OK       bool   `json:"ok"`
	Attached bool   `json:"attached"`
	Note     string `json:"note,omitempty"`
}

func socketPath() string {
	home, _ := os.UserHomeDir()
	return env("NOTIFY_SOCKET", filepath.Join(home, ".config/claude-tg-bot/notify.sock"))
}

// ---------- bot side ----------

// serveNotify accepts hand-offs on a unix socket only the owner can reach.
func serveNotify(ctx context.Context, b *bot.Bot) {
	p := socketPath()
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.Remove(p) // stale socket from a previous run
	ln, err := net.Listen("unix", p)
	if err != nil {
		log.Printf("notify socket: %v (CLI hand-off disabled)", err)
		return
	}
	os.Chmod(p, 0o600)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /notify", func(w http.ResponseWriter, r *http.Request) {
		var req notifyReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil || strings.TrimSpace(req.Text) == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		resp, err := handoff(ctx, b, req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	})
	mux.HandleFunc("POST /file", func(w http.ResponseWriter, r *http.Request) {
		var req fileReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil || req.Path == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := sendFile(ctx, b, req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /permission", func(w http.ResponseWriter, r *http.Request) {
		var req permReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(askPermission(ctx, b, req))
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		srv.Close()
		os.Remove(p)
	}()
	log.Printf("notify socket: %s", p)
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("notify socket: %v", err)
	}
}

func notifyUser() (int64, error) {
	if v := os.Getenv("NOTIFY_USER_ID"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || !cfg.AllowedUsers[id] {
			return 0, fmt.Errorf("NOTIFY_USER_ID %q is not in ALLOWED_USER_IDS", v)
		}
		return id, nil
	}
	if len(cfg.AllowedUsers) == 1 {
		for id := range cfg.AllowedUsers {
			return id, nil
		}
	}
	return 0, errors.New("several ALLOWED_USER_IDS: set NOTIFY_USER_ID in .env")
}

func handoff(ctx context.Context, b *bot.Bot, req notifyReq) (notifyResp, error) {
	uid, err := notifyUser()
	if err != nil {
		return notifyResp{}, err
	}
	resp := notifyResp{OK: true}
	dir, derr := insideRoot(req.ProjectDir)

	mu.Lock()
	switch {
	case !reUUID.MatchString(req.SessionID):
		resp.Note = "session id unknown, not attached"
	case derr != nil:
		resp.Note = derr.Error() + ", not attached"
	case running && runner == uid:
		resp.Note = "bot is busy with another task, not attached"
	default:
		u := user(uid)
		u.SessionID, u.ProjectDir = strings.ToLower(req.SessionID), dir
		saveState()
		resp.Attached = true
	}
	mu.Unlock()

	footer := "🔗 Sessiya botga ulandi: javob yozsang shu suhbat davom etadi."
	if !resp.Attached {
		footer = "Sessiya ulanmadi: " + resp.Note
	}
	head := "💻 **Kompyuterdagi Claude** · `" + filepath.Base(req.ProjectDir) + "`\n\n"
	sendLong(ctx, b, uid, head+strings.TrimSpace(req.Text), footer)
	return resp, nil
}

// sendFile uploads a local file as a Telegram document: to the running job's
// chat when the request carries its token, otherwise to the notify user.
func sendFile(ctx context.Context, b *bot.Bot, req fileReq) error {
	var chat int64
	if req.Token != "" {
		mu.Lock()
		ok := running && req.Token == jobToken
		chat = jobChat
		mu.Unlock()
		if !ok {
			return errors.New("no bot job is running for this request")
		}
	} else {
		uid, err := notifyUser()
		if err != nil {
			return err
		}
		chat = uid
	}
	if !filepath.IsAbs(req.Path) {
		return errors.New("path must be absolute")
	}
	f, err := os.Open(req.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	switch {
	case err != nil:
		return err
	case !fi.Mode().IsRegular():
		return errors.New("not a regular file: " + req.Path)
	case fi.Size() == 0:
		return errors.New("file is empty: " + req.Path)
	case fi.Size() > maxUpload:
		return fmt.Errorf("file is %d MB, Telegram bots can send at most 50 MB", fi.Size()>>20)
	}
	caption := []rune(strings.TrimSpace(req.Caption))
	if len(caption) > 1000 {
		caption = append(caption[:1000], '…')
	}
	_, err = b.SendDocument(ctx, &bot.SendDocumentParams{
		ChatID:   chat,
		Document: &models.InputFileUpload{Filename: filepath.Base(req.Path), Data: f},
		Caption:  string(caption),
	})
	return err
}

// insideRoot resolves p and checks it is a directory inside ROOT_DIR.
func insideRoot(p string) (string, error) {
	p, err := filepath.EvalSymlinks(filepath.Clean(p))
	if err != nil {
		return "", errors.New("folder not found")
	}
	if rel, err := filepath.Rel(cfg.RootDir, p); err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", errors.New("folder is outside ROOT_DIR " + cfg.RootDir)
	}
	if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
		return "", errors.New("not a folder: " + p)
	}
	return p, nil
}

// ---------- MCP side ----------

const notifyToolDesc = "Send a message to the user's Telegram through their claude-tg-bot, " +
	"and hand this session over to the bot so the user can continue this same conversation from Telegram. " +
	"Call it only when the user asked to be told the result via Telegram or the bot. " +
	"Call it once, at the end, with the final result: what was done, what is left, anything the user must decide. " +
	"Keep it short; use only simple Markdown (bold, italic, inline code, code blocks, '-' lists), no tables. " +
	"Write in the user's language. After it succeeds, stop working: the user continues from Telegram."

const sendFileDesc = "Send a file from this computer to the user's Telegram chat as a document (at most 50 MB). " +
	"Call it only when the user asked to get a file in Telegram. Unlike telegram_notify it does not hand the session over, " +
	"so it can be called several times and work can go on after it."

var sendFileToolDef = map[string]any{
	"name":        "telegram_send_file",
	"description": sendFileDesc,
	"inputSchema": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path":    map[string]any{"type": "string", "description": "Path of the file, absolute or relative to the working directory."},
			"caption": map[string]any{"type": "string", "description": "Optional short caption, plain text."},
		},
		"required": []string{"path"},
	},
}

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// runMCP speaks newline-delimited JSON-RPC 2.0 on stdin/stdout.
func runMCP() {
	log.SetOutput(os.Stderr) // stdout belongs to the protocol
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 16<<20)
	out := json.NewEncoder(os.Stdout)
	reply := func(id json.RawMessage, result any) {
		out.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	fail := func(id json.RawMessage, code int, msg string) {
		out.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}})
	}

	for in.Scan() {
		var m rpcMsg
		if err := json.Unmarshal(in.Bytes(), &m); err != nil {
			fail(nil, -32700, "parse error")
			continue
		}
		if len(m.ID) == 0 {
			continue // notification
		}
		switch m.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			json.Unmarshal(m.Params, &p)
			if p.ProtocolVersion == "" {
				p.ProtocolVersion = "2025-06-18"
			}
			reply(m.ID, map[string]any{
				"protocolVersion": p.ProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "claude-tg-bot", "version": "1.0.0"},
			})
		case "ping":
			reply(m.ID, map[string]any{})
		case "tools/list":
			if os.Getenv(jobEnv) != "" {
				reply(m.ID, map[string]any{"tools": []any{permToolDef, sendFileToolDef}})
				continue
			}
			reply(m.ID, map[string]any{"tools": []any{map[string]any{
				"name":        "telegram_notify",
				"description": notifyToolDesc,
				"inputSchema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"message": map[string]any{"type": "string", "description": "The result to send, in simple Markdown."},
					},
					"required": []string{"message"},
				},
			}, sendFileToolDef}})
		case "tools/call":
			var p struct {
				Name      string `json:"name"`
				Arguments struct {
					Message  string          `json:"message"`
					Path     string          `json:"path"`
					Caption  string          `json:"caption"`
					ToolName string          `json:"tool_name"`
					Input    json.RawMessage `json:"input"`
				} `json:"arguments"`
			}
			if json.Unmarshal(m.Params, &p) != nil {
				fail(m.ID, -32602, "bad params")
				continue
			}
			if p.Name == "permission_prompt" && os.Getenv(jobEnv) != "" {
				reply(m.ID, map[string]any{
					"content": []any{map[string]any{"type": "text", "text": callPermission(p.Arguments.ToolName, p.Arguments.Input)}},
				})
				continue
			}
			if p.Name == "telegram_send_file" {
				text, isErr := callSendFile(p.Arguments.Path, p.Arguments.Caption)
				reply(m.ID, map[string]any{
					"content": []any{map[string]any{"type": "text", "text": text}},
					"isError": isErr,
				})
				continue
			}
			if p.Name != "telegram_notify" || os.Getenv(jobEnv) != "" {
				fail(m.ID, -32602, "unknown tool")
				continue
			}
			text, isErr := callNotify(p.Arguments.Message)
			reply(m.ID, map[string]any{
				"content": []any{map[string]any{"type": "text", "text": text}},
				"isError": isErr,
			})
		default:
			fail(m.ID, -32601, "method not found")
		}
	}
}

var permToolDef = map[string]any{
	"name":        "permission_prompt",
	"description": "Internal: asks the user in Telegram to approve a tool call or answer a question. Called by Claude Code, not by the model.",
	"inputSchema": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"tool_name":   map[string]any{"type": "string"},
			"input":       map[string]any{"type": "object"},
			"tool_use_id": map[string]any{"type": "string"},
		},
		"required": []string{"tool_name", "input"},
	},
}

func socketClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socketPath())
		},
	}}
}

// callPermission waits, without a time limit, for the user's answer; the bot
// ends the wait when the job stops or times out.
func callPermission(tool string, input json.RawMessage) string {
	deny := func(msg string) string {
		data, _ := json.Marshal(permResult{Behavior: "deny", Message: msg})
		return string(data)
	}
	body, _ := json.Marshal(permReq{Token: os.Getenv(jobEnv), ToolName: tool, Input: input})
	r, err := socketClient(0).Post("http://bot/permission", "application/json", strings.NewReader(string(body)))
	if err != nil {
		return deny("claude-tg-bot is not reachable: " + err.Error())
	}
	defer r.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if r.StatusCode != http.StatusOK {
		return deny("bot refused: " + strings.TrimSpace(string(data)))
	}
	return strings.TrimSpace(string(data))
}

func callSendFile(path, caption string) (string, bool) {
	if strings.TrimSpace(path) == "" {
		return "path is empty", true
	}
	if !filepath.IsAbs(path) {
		_, dir := currentSession()
		path = filepath.Join(dir, path)
	}
	path = filepath.Clean(path)
	body, _ := json.Marshal(fileReq{Path: path, Caption: caption, Token: os.Getenv(jobEnv)})

	// uploads of up to 50 MB can take a while on a slow link
	r, err := socketClient(5*time.Minute).Post("http://bot/file", "application/json", strings.NewReader(string(body)))
	if err != nil {
		return "claude-tg-bot is not reachable (is the service running?): " + err.Error(), true
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusNoContent {
		data, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		return "file not sent: " + strings.TrimSpace(string(data)), true
	}
	return "Sent " + filepath.Base(path) + " to Telegram.", false
}

func callNotify(msg string) (string, bool) {
	if strings.TrimSpace(msg) == "" {
		return "message is empty", true
	}
	sid, dir := currentSession()
	body, _ := json.Marshal(notifyReq{Text: msg, SessionID: sid, ProjectDir: dir})

	r, err := socketClient(30*time.Second).Post("http://bot/notify", "application/json", strings.NewReader(string(body)))
	if err != nil {
		return "claude-tg-bot is not reachable (is the service running?): " + err.Error(), true
	}
	defer r.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if r.StatusCode != http.StatusOK {
		return "bot refused: " + strings.TrimSpace(string(data)), true
	}
	var resp notifyResp
	json.Unmarshal(data, &resp)
	if resp.Attached {
		return "Sent to Telegram. The bot is now attached to this session; stop here, the user continues from Telegram.", false
	}
	return "Sent to Telegram, but the session was not attached: " + resp.Note, false
}

// currentSession finds the id and folder of the Claude Code session that
// started this process. Claude Code keeps ~/.claude/sessions/<pid>.json up to
// date (it follows /clear), so that wins over the environment.
func currentSession() (sid, dir string) {
	dir, _ = os.Getwd()
	home, _ := os.UserHomeDir()
	if data, err := os.ReadFile(filepath.Join(home, ".claude/sessions", strconv.Itoa(os.Getppid())+".json")); err == nil {
		var s struct {
			SessionID string `json:"sessionId"`
			Cwd       string `json:"cwd"`
		}
		if json.Unmarshal(data, &s) == nil && s.SessionID != "" {
			if s.Cwd != "" {
				dir = s.Cwd
			}
			return s.SessionID, dir
		}
	}
	return os.Getenv("CLAUDE_CODE_SESSION_ID"), dir
}

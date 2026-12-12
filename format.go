package main

import (
	"regexp"
	"strings"
)

// Claude answers in Markdown; Telegram shows it raw unless converted.
// mdToHTML turns the common subset into Telegram's HTML parse mode:
// fenced code, inline code, bold, italic, strikethrough, links, headings, lists.
// Tables and nesting are left as text: Telegram cannot render them.

var (
	reLink   = regexp.MustCompile(`\[([^\]\n]+)\]\((https?://[^)\s"]+)\)`)
	reBold   = regexp.MustCompile(`\*\*([^*\n]+?)\*\*`)
	reBold2  = regexp.MustCompile(`__([^_\n]+?)__`)
	reItalic = regexp.MustCompile(`(^|[^\w*])\*([^*\s][^*\n]*?)\*([^\w*]|$)`)
	reStrike = regexp.MustCompile(`~~([^~\n]+?)~~`)
	reHead   = regexp.MustCompile(`^#{1,6}\s+(.+)$`)
	reBullet = regexp.MustCompile(`^(\s*)[-*+]\s+`)
	reHR     = regexp.MustCompile(`^\s*(?:-{3,}|\*{3,}|_{3,})\s*$`)
)

func escapeHTML(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func mdToHTML(md string) string {
	var out strings.Builder
	lines := strings.Split(md, "\n")
	inFence := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if !inFence {
				lang := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
				if lang != "" && !strings.ContainsAny(lang, `<>&" `) {
					out.WriteString(`<pre><code class="language-` + lang + `">`)
				} else {
					out.WriteString("<pre><code>")
				}
			} else {
				out.WriteString("</code></pre>")
			}
			inFence = !inFence
			// the newline after the fence belongs to the code, not the text
			if i < len(lines)-1 && inFence {
				continue
			}
		} else if inFence {
			out.WriteString(escapeHTML(line))
			if i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i+1]), "```") {
				continue // no trailing newline before closing fence
			}
		} else {
			out.WriteString(inlineLine(line))
		}
		if i < len(lines)-1 {
			out.WriteByte('\n')
		}
	}
	if inFence {
		out.WriteString("</code></pre>")
	}
	return out.String()
}

func inlineLine(line string) string {
	if reHR.MatchString(line) {
		return "──────────"
	}
	if m := reHead.FindStringSubmatch(line); m != nil {
		return "<b>" + inline(m[1]) + "</b>"
	}
	if m := reBullet.FindStringSubmatch(line); m != nil {
		return m[1] + "• " + inline(line[len(m[0]):])
	}
	return inline(line)
}

// inline formats one line; text inside `code` spans is never formatted.
func inline(s string) string {
	parts := strings.Split(s, "`")
	if len(parts)%2 == 0 { // unbalanced backtick: treat literally
		return formatText(s)
	}
	var b strings.Builder
	for i, p := range parts {
		if i%2 == 1 {
			b.WriteString("<code>" + escapeHTML(p) + "</code>")
		} else {
			b.WriteString(formatText(p))
		}
	}
	return b.String()
}

func formatText(s string) string {
	s = escapeHTML(s)
	s = reLink.ReplaceAllString(s, `<a href="$2">$1</a>`)
	s = reBold.ReplaceAllString(s, "<b>$1</b>")
	s = reBold2.ReplaceAllString(s, "<b>$1</b>")
	s = reStrike.ReplaceAllString(s, "<s>$1</s>")
	s = reItalic.ReplaceAllString(s, "$1<i>$2</i>$3")
	return s
}

// splitMarkdown cuts md into pieces of at most limit runes on line
// boundaries, closing and reopening a code fence that a cut falls inside,
// so each piece converts to valid HTML on its own.
func splitMarkdown(md string, limit int) []string {
	var chunks []string
	var cur strings.Builder
	curLen := 0
	fence := "" // opening fence line while inside a code block

	flush := func() {
		if curLen == 0 {
			return
		}
		if fence != "" {
			cur.WriteString("\n```")
		}
		chunks = append(chunks, strings.TrimRight(cur.String(), "\n"))
		cur.Reset()
		curLen = 0
		if fence != "" {
			cur.WriteString(fence + "\n")
			curLen = len([]rune(fence)) + 1
		}
	}

	for _, line := range strings.Split(md, "\n") {
		r := []rune(line)
		// a single line longer than the limit is hard-cut
		for len(r) > limit {
			flush()
			chunks = append(chunks, string(r[:limit]))
			r = r[limit:]
		}
		if curLen+len(r)+1 > limit {
			flush()
		}
		cur.WriteString(string(r) + "\n")
		curLen += len(r) + 1
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "```") {
			if fence == "" {
				fence = t
			} else {
				fence = ""
			}
		}
	}
	fence = "" // final chunk: mdToHTML closes an open fence itself
	flush()
	return chunks
}

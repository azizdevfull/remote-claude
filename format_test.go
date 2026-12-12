package main

import (
	"strings"
	"testing"
)

func TestMdToHTML(t *testing.T) {
	cases := []struct{ in, want string }{
		{"**Files:** `a<b>.go`, x & y", "<b>Files:</b> <code>a&lt;b&gt;.go</code>, x &amp; y"},
		{"## Title", "<b>Title</b>"},
		{"- one\n- two", "• one\n• two"},
		{"*it* and snake_case_name", "<i>it</i> and snake_case_name"},
		{"2 * 3 * 4", "2 * 3 * 4"},
		{"see [docs](https://x.io/a?b=1&c=2)", `see <a href="https://x.io/a?b=1&amp;c=2">docs</a>`},
		{"```go\nif a < b {\n}\n```\nok", "<pre><code class=\"language-go\">if a &lt; b {\n}</code></pre>\nok"},
		{"```\nopen fence", "<pre><code>open fence</code></pre>"},
		{"`**not bold**`", "<code>**not bold**</code>"},
	}
	for _, c := range cases {
		if got := mdToHTML(c.in); got != c.want {
			t.Errorf("mdToHTML(%q)\n got: %q\nwant: %q", c.in, got, c.want)
		}
	}
}

func TestSplitMarkdownKeepsFences(t *testing.T) {
	md := "intro\n```go\n" + strings.Repeat("line of code\n", 50) + "```\nend"
	chunks := splitMarkdown(md, 120)
	if len(chunks) < 2 {
		t.Fatalf("expected several chunks, got %d", len(chunks))
	}
	for i, c := range chunks {
		if n := len([]rune(c)); n > 130 {
			t.Errorf("chunk %d too long: %d", i, n)
		}
		h := mdToHTML(c)
		if strings.Count(h, "<pre>") != strings.Count(h, "</pre>") {
			t.Errorf("chunk %d has unbalanced <pre>: %q", i, h)
		}
	}
	if !strings.HasSuffix(chunks[len(chunks)-1], "end") {
		t.Errorf("last chunk lost the tail: %q", chunks[len(chunks)-1])
	}
}

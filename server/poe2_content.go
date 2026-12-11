package server

import (
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strings"
	"time"
)

// Poe2ContentNode is a node of the ProseMirror (TipTap) document used for POE2 community content.
type Poe2ContentNode struct {
	Type    string
	Attrs   map[string]interface{}
	Content []*Poe2ContentNode
	Text    string
	Marks   []*Poe2ContentMark
}

type Poe2ContentMark struct {
	Type  string
	Attrs map[string]interface{}
}

// poe2ContentNodeFromJSON builds a node from generically decoded JSON. Fields of unexpected types
// are ignored rather than treated as errors so that one odd node doesn't prevent rendering a post.
func poe2ContentNodeFromJSON(m map[string]interface{}) *Poe2ContentNode {
	n := &Poe2ContentNode{}
	n.Type, _ = m["type"].(string)
	n.Text, _ = m["text"].(string)
	n.Attrs, _ = m["attrs"].(map[string]interface{})
	if content, ok := m["content"].([]interface{}); ok {
		for _, c := range content {
			if c, ok := c.(map[string]interface{}); ok {
				n.Content = append(n.Content, poe2ContentNodeFromJSON(c))
			}
		}
	}
	if marks, ok := m["marks"].([]interface{}); ok {
		for _, mark := range marks {
			if mark, ok := mark.(map[string]interface{}); ok {
				typ, _ := mark["type"].(string)
				attrs, _ := mark["attrs"].(map[string]interface{})
				n.Marks = append(n.Marks, &Poe2ContentMark{Type: typ, Attrs: attrs})
			}
		}
	}
	return n
}

var poe2BaseURL = &url.URL{Scheme: "https", Host: "pathofexile2.com", Path: "/"}

// Poe2ContentToHTML renders POE2 community content as sanitized HTML. The content is normally a
// ProseMirror document, but a plain string is rendered as escaped text.
func Poe2ContentToHTML(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	switch v := v.(type) {
	case string:
		return "<p>" + html.EscapeString(v) + "</p>", nil
	case map[string]interface{}:
		var b strings.Builder
		renderPoe2Node(&b, poe2ContentNodeFromJSON(v))
		return b.String(), nil
	}
	return "", fmt.Errorf("unexpected content type: %T", v)
}

// safePoe2URL resolves the given URL against the POE2 site and returns it only if it is http(s).
func safePoe2URL(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	u = poe2BaseURL.ResolveReference(u)
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	return u.String(), true
}

func poe2StringAttr(attrs map[string]interface{}, key string) string {
	s, _ := attrs[key].(string)
	return s
}

func poe2IntAttr(attrs map[string]interface{}, key string, def int) int {
	if f, ok := attrs[key].(float64); ok {
		return int(f)
	}
	return def
}

func poe2AlignStyle(attrs map[string]interface{}) string {
	switch align := poe2StringAttr(attrs, "textAlign"); align {
	case "left", "center", "right", "justify":
		return ` style="text-align: ` + align + `"`
	}
	return ""
}

func renderPoe2Children(b *strings.Builder, n *Poe2ContentNode) {
	for _, c := range n.Content {
		if c != nil {
			renderPoe2Node(b, c)
		}
	}
}

func renderPoe2Wrapped(b *strings.Builder, n *Poe2ContentNode, open, close string) {
	b.WriteString(open)
	renderPoe2Children(b, n)
	b.WriteString(close)
}

func renderPoe2Node(b *strings.Builder, n *Poe2ContentNode) {
	switch n.Type {
	case "text":
		renderPoe2Text(b, n)
	case "paragraph":
		renderPoe2Wrapped(b, n, "<p"+poe2AlignStyle(n.Attrs)+">", "</p>")
	case "heading":
		level := poe2IntAttr(n.Attrs, "level", 1)
		if level < 1 {
			level = 1
		} else if level > 6 {
			level = 6
		}
		renderPoe2Wrapped(b, n, fmt.Sprintf("<h%d%v>", level, poe2AlignStyle(n.Attrs)), fmt.Sprintf("</h%d>", level))
	case "bulletList":
		renderPoe2Wrapped(b, n, "<ul>", "</ul>")
	case "orderedList":
		open := "<ol>"
		if start := poe2IntAttr(n.Attrs, "start", 1); start != 1 {
			open = fmt.Sprintf(`<ol start="%d">`, start)
		}
		renderPoe2Wrapped(b, n, open, "</ol>")
	case "listItem":
		renderPoe2Wrapped(b, n, "<li>", "</li>")
	case "hardBreak":
		b.WriteString("<br />")
	case "horizontalRule":
		b.WriteString("<hr />")
	case "blockquote":
		renderPoe2Wrapped(b, n, "<blockquote>", "</blockquote>")
	case "codeBlock":
		renderPoe2Wrapped(b, n, "<pre><code>", "</code></pre>")
	case "spoiler":
		// Same markup as POE1 forum spoilers so that the existing styles and toggle work.
		renderPoe2Wrapped(b, n,
			`<div class="spoiler spoilerHidden"><div class="spoilerTitle"><span>Spoiler</span><input type="button" value="Show" onclick="POE.Forum.SpoilerClick(this)" /></div><div class="spoilerContent">`,
			`</div></div>`)
	case "image":
		if src, ok := safePoe2URL(poe2StringAttr(n.Attrs, "src")); ok {
			b.WriteString(`<img src="` + html.EscapeString(src) + `"`)
			if alt := poe2StringAttr(n.Attrs, "alt"); alt != "" {
				b.WriteString(` alt="` + html.EscapeString(alt) + `"`)
			}
			b.WriteString(" />")
		}
	case "youtube":
		if src, ok := safePoe2URL(poe2StringAttr(n.Attrs, "src")); ok {
			escaped := html.EscapeString(src)
			b.WriteString(`<p><a href="` + escaped + `" rel="nofollow noopener noreferrer">` + escaped + `</a></p>`)
		}
	case "datetime":
		date := poe2StringAttr(n.Attrs, "date")
		text := date
		if t, err := time.Parse(time.RFC3339, date); err == nil {
			text = t.UTC().Format("Jan 2, 2006, 3:04 PM MST")
		}
		b.WriteString(`<time datetime="` + html.EscapeString(date) + `">` + html.EscapeString(text) + `</time>`)
	case "table":
		renderPoe2Wrapped(b, n, "<table>", "</table>")
	case "tableRow":
		renderPoe2Wrapped(b, n, "<tr>", "</tr>")
	case "tableHeader":
		renderPoe2Wrapped(b, n, "<th>", "</th>")
	case "tableCell":
		renderPoe2Wrapped(b, n, "<td>", "</td>")
	default:
		renderPoe2Children(b, n)
	}
}

func renderPoe2Text(b *strings.Builder, n *Poe2ContentNode) {
	var closers []string
	for _, m := range n.Marks {
		if m == nil {
			continue
		}
		var open, close string
		switch m.Type {
		case "bold":
			open, close = "<strong>", "</strong>"
		case "italic":
			open, close = "<em>", "</em>"
		case "underline":
			open, close = "<u>", "</u>"
		case "strike":
			open, close = "<s>", "</s>"
		case "code":
			open, close = "<code>", "</code>"
		case "link":
			if href, ok := safePoe2URL(poe2StringAttr(m.Attrs, "href")); ok {
				open, close = `<a href="`+html.EscapeString(href)+`" rel="nofollow noopener noreferrer">`, "</a>"
			}
		}
		if open != "" {
			b.WriteString(open)
			closers = append(closers, close)
		}
	}
	b.WriteString(html.EscapeString(n.Text))
	for i := len(closers) - 1; i >= 0; i-- {
		b.WriteString(closers[i])
	}
}

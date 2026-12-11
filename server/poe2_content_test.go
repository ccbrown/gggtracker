package server

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func poe2FixtureContent(t *testing.T, id int) json.RawMessage {
	b, err := os.ReadFile("testdata/poe2-posts.json")
	require.NoError(t, err)
	var root struct {
		Data []struct {
			Id      int             `json:"id"`
			Content json.RawMessage `json:"content"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(b, &root))
	for _, p := range root.Data {
		if p.Id == id {
			return p.Content
		}
	}
	t.Fatalf("post %v not found in fixture", id)
	return nil
}

func renderPoe2(t *testing.T, content string) string {
	html, err := Poe2ContentToHTML(json.RawMessage(content))
	require.NoError(t, err)
	return html
}

func TestPoe2ContentToHTML_Fixtures(t *testing.T) {
	t.Run("Announcement", func(t *testing.T) {
		html, err := Poe2ContentToHTML(poe2FixtureContent(t, 1425))
		require.NoError(t, err)
		assert.Contains(t, html, "<h1>Path of Exile 2 Fully Releases Soon - What You Need to Know</h1>")
		assert.Contains(t, html, `<h2 style="text-align: center">Path of Exile 2 Full Release Timing</h2>`)
		assert.Contains(t, html, `<img src="https://web.poecdn.com/public/news/2026-12-11/100_POE2_Infographic_LaunchTimes_04.png" alt="Map" />`)
		assert.Contains(t, html, `<time datetime="2026-12-11T07:00:00.000Z">Dec 11, 2026, 7:00 AM UTC</time>`)
		assert.Contains(t, html, "We can’t wait to share this journey with all of you.")
	})

	t.Run("YouTube", func(t *testing.T) {
		html, err := Poe2ContentToHTML(poe2FixtureContent(t, 1409))
		require.NoError(t, err)
		assert.Contains(t, html, `<p><a href="https://youtu.be/`)
		assert.NotContains(t, html, "<iframe")
	})

	t.Run("Blockquote", func(t *testing.T) {
		html, err := Poe2ContentToHTML(poe2FixtureContent(t, 1378))
		require.NoError(t, err)
		assert.Contains(t, html, "<blockquote><p>Players now gain +6 to Accuracy Rating per Level (previously +3)")
	})

	t.Run("Link", func(t *testing.T) {
		html, err := Poe2ContentToHTML(poe2FixtureContent(t, 1110))
		require.NoError(t, err)
		assert.Contains(t, html, `<a href="https://github.com/Alzucard/poe2-forum-classic-layout/releases" rel="nofollow noopener noreferrer">https://github.com/Alzucard/poe2-forum-classic-layout/releases</a>`)
	})

	t.Run("Spoiler", func(t *testing.T) {
		html, err := Poe2ContentToHTML(poe2FixtureContent(t, 602))
		require.NoError(t, err)
		assert.Equal(t, `<div class="spoiler spoilerHidden"><div class="spoilerTitle"><span>Spoiler</span><input type="button" value="Show" onclick="POE.Forum.SpoilerClick(this)" /></div><div class="spoilerContent"><p>No</p></div></div><p></p>`, html)
	})
}

func TestPoe2ContentToHTML(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", renderPoe2(t, ""))
		assert.Equal(t, "", renderPoe2(t, "null"))
	})

	t.Run("String", func(t *testing.T) {
		assert.Equal(t, "<p>a &lt;b&gt; c</p>", renderPoe2(t, `"a <b> c"`))
	})

	t.Run("Invalid", func(t *testing.T) {
		_, err := Poe2ContentToHTML(json.RawMessage(`[1, 2]`))
		assert.Error(t, err)
	})

	t.Run("Marks", func(t *testing.T) {
		assert.Equal(t, "<p><strong><em><u><s><code>x</code></s></u></em></strong> y</p>", renderPoe2(t, `{"type": "doc", "content": [
			{"type": "paragraph", "content": [
				{"type": "text", "text": "x", "marks": [{"type": "bold"}, {"type": "italic"}, {"type": "underline"}, {"type": "strike"}, {"type": "code"}]},
				{"type": "text", "text": " y", "marks": [{"type": "unknown"}]}
			]}
		]}`))
	})

	t.Run("Blocks", func(t *testing.T) {
		assert.Equal(t,
			`<h3>h</h3><h6>deep</h6><ul><li><p>a</p></li></ul><ol start="3"><li>b<br />c</li></ol><ol><li>d</li></ol><hr /><pre><code>e &amp; f</code></pre><table><tr><th>g</th><td>i</td></tr></table>`,
			renderPoe2(t, `{"type": "doc", "content": [
				{"type": "heading", "attrs": {"level": 3}, "content": [{"type": "text", "text": "h"}]},
				{"type": "heading", "attrs": {"level": 9}, "content": [{"type": "text", "text": "deep"}]},
				{"type": "bulletList", "content": [{"type": "listItem", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "a"}]}]}]},
				{"type": "orderedList", "attrs": {"start": 3}, "content": [{"type": "listItem", "content": [{"type": "text", "text": "b"}, {"type": "hardBreak"}, {"type": "text", "text": "c"}]}]},
				{"type": "orderedList", "attrs": {"start": 1}, "content": [{"type": "listItem", "content": [{"type": "text", "text": "d"}]}]},
				{"type": "horizontalRule"},
				{"type": "codeBlock", "content": [{"type": "text", "text": "e & f"}]},
				{"type": "table", "content": [{"type": "tableRow", "content": [
					{"type": "tableHeader", "content": [{"type": "text", "text": "g"}]},
					{"type": "tableCell", "content": [{"type": "text", "text": "i"}]}
				]}]}
			]}`))
	})

	t.Run("UnknownNodesRenderChildren", func(t *testing.T) {
		assert.Equal(t, "<p>inside</p>", renderPoe2(t, `{"type": "doc", "content": [
			{"type": "someFutureNode", "attrs": {"x": 1}, "content": [{"type": "paragraph", "content": [{"type": "text", "text": "inside"}]}]},
			{"type": "anotherOne"},
			null
		]}`))
	})

	t.Run("EscapesText", func(t *testing.T) {
		assert.Equal(t, "<p>&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt; &amp; &#39;</p>", renderPoe2(t, `{"type": "doc", "content": [
			{"type": "paragraph", "content": [{"type": "text", "text": "<script>alert(\"x\")</script> & '"}]}
		]}`))
	})

	t.Run("EscapesAttributes", func(t *testing.T) {
		assert.Equal(t,
			`<p><img src="https://example.com/a.png?a=1&amp;b=&#34;&gt;&lt;script&gt;" alt="&#34; onerror=&#34;alert(1)" /></p>`,
			renderPoe2(t, `{"type": "doc", "content": [{"type": "paragraph", "content": [
				{"type": "image", "attrs": {"src": "https://example.com/a.png?a=1&b=\"><script>", "alt": "\" onerror=\"alert(1)"}}
			]}]}`))
	})

	t.Run("IgnoresUnknownAlignment", func(t *testing.T) {
		assert.Equal(t, "<p>x</p>", renderPoe2(t, `{"type": "paragraph", "attrs": {"textAlign": "center\"><script>"}, "content": [{"type": "text", "text": "x"}]}`))
	})

	t.Run("RejectsUnsafeURLs", func(t *testing.T) {
		assert.Equal(t, "<p>click</p>", renderPoe2(t, `{"type": "paragraph", "content": [
			{"type": "text", "text": "click", "marks": [{"type": "link", "attrs": {"href": "javascript:alert(1)"}}]}
		]}`))
		assert.Equal(t, "<p>click</p>", renderPoe2(t, `{"type": "paragraph", "content": [
			{"type": "text", "text": "click", "marks": [{"type": "link", "attrs": {"href": " JavaScript:alert(1)"}}]}
		]}`))
		assert.Equal(t, "<p></p>", renderPoe2(t, `{"type": "paragraph", "content": [
			{"type": "image", "attrs": {"src": "data:image/svg+xml;base64,PHN2Zz4="}},
			{"type": "youtube", "attrs": {"src": "vbscript:x"}},
			{"type": "image", "attrs": {"src": 42}},
			{"type": "image", "attrs": {"src": ""}},
			{"type": "image"}
		]}`))
		assert.Equal(t, "<p>click</p>", renderPoe2(t, `{"type": "paragraph", "content": [
			{"type": "text", "text": "click", "marks": [{"type": "link", "attrs": {"href": ""}}]}
		]}`))
	})

	t.Run("ResolvesRelativeURLs", func(t *testing.T) {
		assert.Equal(t, `<p><a href="https://pathofexile2.com/community/post/683" rel="nofollow noopener noreferrer">notes</a></p>`, renderPoe2(t, `{"type": "paragraph", "content": [
			{"type": "text", "text": "notes", "marks": [{"type": "link", "attrs": {"href": "/community/post/683"}}]}
		]}`))
	})

	t.Run("IgnoresMistypedFields", func(t *testing.T) {
		assert.Equal(t, "<p>a</p><p></p><p>b</p><p><strong>c</strong>d</p>", renderPoe2(t, `{"type": "doc", "content": [
			{"type": "paragraph", "attrs": [], "content": [{"type": "text", "text": "a"}]},
			{"type": "paragraph", "content": "str"},
			{"type": "paragraph", "content": [{"type": "text", "text": 5}, "x", 7, {"type": "text", "text": "b"}]},
			{"type": "paragraph", "content": [
				{"type": "text", "text": "c", "marks": [{"type": "bold"}, "x", {"type": 3}]},
				{"type": "text", "text": "d", "marks": {"type": "bold"}}
			]},
			{"type": 5, "content": [{"type": "text", "text": ""}]}
		]}`))
	})

	t.Run("UnparseableDatetime", func(t *testing.T) {
		assert.Equal(t, `<time datetime="soon&lt;b&gt;">soon&lt;b&gt;</time>`, renderPoe2(t, `{"type": "datetime", "attrs": {"date": "soon<b>"}}`))
	})
}

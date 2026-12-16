package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePoe2StaffFeed(t *testing.T) {
	b, err := os.ReadFile("testdata/poe2-staff.rss")
	require.NoError(t, err)

	ids, err := ParsePoe2StaffFeed(b)
	require.NoError(t, err)
	assert.Equal(t, []int{10735, 9380, 8974}, ids)

	t.Run("Malformed", func(t *testing.T) {
		_, err := ParsePoe2StaffFeed([]byte("<rss><channel><item>"))
		assert.Error(t, err)
	})

	t.Run("UnexpectedLink", func(t *testing.T) {
		ids, err := ParsePoe2StaffFeed([]byte(`<rss><channel>
			<item><link>https://pathofexile2.com/community</link></item>
			<item><link>https://pathofexile2.com/br/community/post/42</link></item>
		</channel></rss>`))
		require.NoError(t, err)
		assert.Equal(t, []int{42}, ids)
	})
}

// testPoe2PostJSON returns the API response for one of the posts in testdata/poe2-posts.json.
func testPoe2PostJSON(t *testing.T, index int) []byte {
	b, err := os.ReadFile("testdata/poe2-posts.json")
	require.NoError(t, err)
	var page struct {
		Data []json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(b, &page))
	return []byte(`{"data":` + string(page.Data[index]) + `}`)
}

func TestParsePoe2Post(t *testing.T) {
	p, err := ParsePoe2Post(testPoe2PostJSON(t, 0))
	require.NoError(t, err)
	assert.Equal(t, 1425, p.Id)
	assert.Equal(t, "Path of Exile 2 Fully Releases Soon - What You Need to Know", p.Title)
	assert.Equal(t, "announcement", p.PostType)
	assert.Equal(t, "announcement", p.CategoryId)
	assert.Equal(t, "News", p.CategoryName)
	assert.Equal(t, "Belakay", p.Poster)
	assert.Equal(t, 0, p.PosterDiscriminator)
	assert.Equal(t, "Belakay#0000", p.PosterName)
	assert.Equal(t, "d3d4ffea-f199-4c75-b188-ab44ba7deb13", p.PosterUUID)
	assert.Equal(t, time.Date(2026, 12, 11, 0, 47, 17, 0, time.UTC), p.Time.UTC())
	assert.Equal(t, "en_US", p.Locale)
	assert.Equal(t, "https://pathofexile2.com/community/post/1425", p.URL)
	assert.Contains(t, p.BodyHTML, "<h1>Path of Exile 2 Fully Releases Soon - What You Need to Know</h1>")

	t.Run("NoDiscriminator", func(t *testing.T) {
		p, err := ParsePoe2Post(testPoe2PostJSON(t, 5))
		require.NoError(t, err)
		assert.Equal(t, "Community Team", p.Poster)
		assert.Equal(t, 0, p.PosterDiscriminator)
		assert.Equal(t, "", p.PosterUUID)
	})

	t.Run("Malformed", func(t *testing.T) {
		_, err := ParsePoe2Post([]byte(`{"data":`))
		assert.Error(t, err)
	})

	t.Run("InvalidId", func(t *testing.T) {
		_, err := ParsePoe2Post([]byte(`{"data":{"id":0,"createTime":"2026-12-11T00:47:17+00:00"}}`))
		assert.Error(t, err)
	})

	t.Run("BadTime", func(t *testing.T) {
		_, err := ParsePoe2Post([]byte(`{"data":{"id":1,"createTime":"yesterday"}}`))
		assert.Error(t, err)
	})

	t.Run("MistypedFields", func(t *testing.T) {
		p, err := ParsePoe2Post([]byte(`{"data":{"id":1,"pinned":"maybe","title":"1.0.0c Hotfix (fixes the hotfix for the hotfix)","createTime":"2026-12-11T00:47:17+00:00"}}`))
		require.NoError(t, err)
		assert.Equal(t, "1.0.0c Hotfix (fixes the hotfix for the hotfix)", p.Title)
	})
}

func TestParsePoe2AuthorName(t *testing.T) {
	for name, expected := range map[string]struct {
		Username      string
		Discriminator int
	}{
		"Stacey_GGG#0000": {"Stacey_GGG", 0},
		"Joel_GGG#1496":   {"Joel_GGG", 1496},
		"Community Team":  {"Community Team", 0},
		"We#ird#0042":     {"We#ird", 42},
		"Trailing#":       {"Trailing#", 0},
		"Not#Numeric":     {"Not#Numeric", 0},
	} {
		username, discriminator := ParsePoe2AuthorName(name)
		assert.Equal(t, expected.Username, username, name)
		assert.Equal(t, expected.Discriminator, discriminator, name)
	}
}

type testActivityDatabase struct {
	mutex   sync.Mutex
	batches [][]Activity
}

func (db *testActivityDatabase) AddActivity(activity []Activity) error {
	db.mutex.Lock()
	defer db.mutex.Unlock()
	db.batches = append(db.batches, activity)
	return nil
}

func (db *testActivityDatabase) Activity(locale *Locale, start string, count int, filter func(a Activity) bool) ([]Activity, string, error) {
	return nil, "", nil
}

func (db *testActivityDatabase) Close() error {
	return nil
}

// Poe2Posts returns the posts added, failing the test if any batch contains duplicates, which
// DynamoDB doesn't allow. Later batches overwrite earlier ones.
func (db *testActivityDatabase) Poe2Posts(t *testing.T) map[int]*Poe2Post {
	db.mutex.Lock()
	defer db.mutex.Unlock()
	posts := map[int]*Poe2Post{}
	for _, batch := range db.batches {
		inBatch := map[int]bool{}
		for _, a := range batch {
			post := a.(*Poe2Post)
			assert.False(t, inBatch[post.Id], "duplicate post %v in batch", post.Id)
			inBatch[post.Id] = true
			posts[post.Id] = post
		}
	}
	return posts
}

func (db *testActivityDatabase) Poe2PostIds(t *testing.T) []int {
	var ids []int
	for id := range db.Poe2Posts(t) {
		ids = append(ids, id)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(ids)))
	return ids
}

// testPoe2Site serves a staff feed and the posts in it.
type testPoe2Site struct {
	mutex sync.Mutex

	// feed is the ids in the staff feed, newest first.
	feed []int

	// statuses overrides the response status for a post.
	statuses map[int]int

	requests []*http.Request
}

func (site *testPoe2Site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	site.mutex.Lock()
	defer site.mutex.Unlock()
	site.requests = append(site.requests, r)

	if r.URL.Path == "/staff.rss" {
		var items strings.Builder
		for _, id := range site.feed {
			fmt.Fprintf(&items, "<item><link>%v</link></item>", Poe2PostURL(id))
		}
		fmt.Fprintf(w, "<rss><channel>%v</channel></rss>", items.String())
		return
	}

	id, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/posts/"))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if status, ok := site.statuses[id]; ok {
		w.WriteHeader(status)
		return
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"data": map[string]interface{}{
			"id":         id,
			"title":      fmt.Sprintf("post %v", id),
			"createTime": time.Date(2026, 12, 20, 0, 0, id, 0, time.UTC).Format(time.RFC3339),
			"author":     map[string]interface{}{"name": "Chris#0000", "staff": true},
		},
	})
}

// Paths returns the paths requested since the last call.
func (site *testPoe2Site) Paths() []string {
	site.mutex.Lock()
	defer site.mutex.Unlock()
	var paths []string
	for _, r := range site.requests {
		paths = append(paths, r.URL.Path)
	}
	site.requests = nil
	return paths
}

func testPoe2Indexer(t *testing.T, site *testPoe2Site) (*Poe2Indexer, *testActivityDatabase) {
	server := httptest.NewServer(site)
	t.Cleanup(server.Close)

	db := &testActivityDatabase{}
	indexer := newPoe2Indexer(Poe2IndexerConfiguration{Database: db})
	indexer.feedURL = server.URL + "/staff.rss"
	indexer.apiURL = server.URL
	indexer.requestInterval = time.Millisecond
	return indexer, db
}

func TestPoe2Indexer_IndexLocale(t *testing.T) {
	t.Run("IndexesFeed", func(t *testing.T) {
		site := &testPoe2Site{feed: []int{3, 2, 1}}
		indexer, db := testPoe2Indexer(t, site)
		require.NoError(t, indexer.indexLocale("pt_BR"))
		assert.Equal(t, []int{3, 2, 1}, db.Poe2PostIds(t))
		assert.Equal(t, "pt_BR", db.Poe2Posts(t)[3].Locale)

		site.mutex.Lock()
		r := site.requests[0]
		site.mutex.Unlock()
		assert.Equal(t, "pt_BR", r.URL.Query().Get("locale"))
		assert.Equal(t, UserAgent, r.Header.Get("User-Agent"))
		assert.Equal(t, []string{"/staff.rss", "/posts/3", "/posts/2", "/posts/1"}, site.Paths())
	})

	t.Run("OnlyFetchesNewPosts", func(t *testing.T) {
		site := &testPoe2Site{feed: []int{2, 1}}
		indexer, db := testPoe2Indexer(t, site)
		require.NoError(t, indexer.indexLocale("pt_BR"))
		site.Paths()

		require.NoError(t, indexer.indexLocale("pt_BR"))
		assert.Equal(t, []string{"/staff.rss"}, site.Paths())

		site.mutex.Lock()
		site.feed = []int{3, 2}
		site.mutex.Unlock()
		require.NoError(t, indexer.indexLocale("pt_BR"))
		assert.Equal(t, []string{"/staff.rss", "/posts/3"}, site.Paths())
		assert.Equal(t, []int{3, 2, 1}, db.Poe2PostIds(t))
		assert.Len(t, db.batches, 2)
	})

	t.Run("RetriesFailedPost", func(t *testing.T) {
		site := &testPoe2Site{feed: []int{2, 1}, statuses: map[int]int{2: http.StatusInternalServerError}}
		indexer, db := testPoe2Indexer(t, site)
		require.NoError(t, indexer.indexLocale("pt_BR"))
		assert.Equal(t, []int{1}, db.Poe2PostIds(t))
		site.Paths()

		site.mutex.Lock()
		delete(site.statuses, 2)
		site.mutex.Unlock()
		require.NoError(t, indexer.indexLocale("pt_BR"))
		assert.Equal(t, []string{"/staff.rss", "/posts/2"}, site.Paths())
		assert.Equal(t, []int{2, 1}, db.Poe2PostIds(t))
	})

	t.Run("SkipsDeletedPost", func(t *testing.T) {
		site := &testPoe2Site{feed: []int{2, 1}, statuses: map[int]int{2: http.StatusNotFound}}
		indexer, db := testPoe2Indexer(t, site)
		require.NoError(t, indexer.indexLocale("pt_BR"))
		site.Paths()

		require.NoError(t, indexer.indexLocale("pt_BR"))
		assert.Equal(t, []string{"/staff.rss"}, site.Paths())
		assert.Equal(t, []int{1}, db.Poe2PostIds(t))
	})

	t.Run("FeedError", func(t *testing.T) {
		site := &testPoe2Site{}
		indexer, db := testPoe2Indexer(t, site)
		indexer.feedURL += ".missing"
		assert.Error(t, indexer.indexLocale("pt_BR"))
		assert.Empty(t, db.Poe2PostIds(t))
	})
}

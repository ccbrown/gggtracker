package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePoe2Posts(t *testing.T) {
	b, err := os.ReadFile("testdata/poe2-posts.json")
	require.NoError(t, err)

	page, err := ParsePoe2Posts(b)
	require.NoError(t, err)
	assert.Equal(t, 6, page.Count)
	assert.Equal(t, 933, page.Total)
	assert.Equal(t, time.Date(2026, 12, 7, 1, 9, 37, 0, time.UTC), page.Oldest.UTC())

	require.Len(t, page.StaffPosts, 3)
	assert.Equal(t, 1425, page.StaffPosts[0].Id)
	assert.Equal(t, 1409, page.StaffPosts[1].Id)
	assert.Equal(t, 115, page.StaffPosts[2].Id)

	p := page.StaffPosts[0]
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

	// This account has no discriminator or uuid.
	p = page.StaffPosts[2]
	assert.Equal(t, "Community Team", p.Poster)
	assert.Equal(t, 0, p.PosterDiscriminator)
	assert.Equal(t, "Community Team", p.PosterName)
	assert.Equal(t, "", p.PosterUUID)

	t.Run("NoPagination", func(t *testing.T) {
		_, err := ParsePoe2Posts([]byte(`{"data":[]}`))
		assert.Error(t, err)
	})

	t.Run("Malformed", func(t *testing.T) {
		_, err := ParsePoe2Posts([]byte(`<html>`))
		assert.Error(t, err)
	})

	t.Run("MalformedPost", func(t *testing.T) {
		page, err := ParsePoe2Posts([]byte(`{
			"data": [
				{"id": "1", "createTime": "2026-12-11T00:00:00+00:00", "author": {"name": "Chris#0000", "staff": true}},
				{"id": 2, "createTime": "2026-12-10T00:00:00+00:00", "author": {"name": "Chris#0000", "staff": "yes"}},
				{"id": 3, "createTime": "2026-12-09T00:00:00+00:00", "author": {"name": "Chris#0000", "staff": true}, "content": {"type": "paragraph", "attrs": []}}
			],
			"meta": {"pagination": {"count": 3, "total": 3}}
		}`))
		require.NoError(t, err)
		assert.Equal(t, 3, page.Count)
		require.Len(t, page.StaffPosts, 1)
		assert.Equal(t, 3, page.StaffPosts[0].Id)
		assert.Equal(t, "<p></p>", page.StaffPosts[0].BodyHTML)
	})

	t.Run("BadTime", func(t *testing.T) {
		page, err := ParsePoe2Posts([]byte(`{
			"data": [
				{"id": 1, "createTime": "yesterday", "author": {"name": "Chris#0000", "staff": true}},
				{"id": 2, "createTime": "2026-12-10T00:00:00+00:00", "author": {"name": "Chris#0000", "staff": false}}
			],
			"meta": {"pagination": {"count": 2, "total": 2}}
		}`))
		require.NoError(t, err)
		assert.Equal(t, 2, page.Count)
		assert.Empty(t, page.StaffPosts)
	})

	t.Run("NothingParseable", func(t *testing.T) {
		_, err := ParsePoe2Posts([]byte(`{
			"data": [
				{"id": "1", "createTime": "2026-12-10T00:00:00+00:00"},
				{"id": 2, "createTime": "yesterday"}
			],
			"meta": {"pagination": {"count": 2, "total": 2}}
		}`))
		assert.Error(t, err)
	})

	t.Run("Empty", func(t *testing.T) {
		page, err := ParsePoe2Posts([]byte(`{"data": [], "meta": {"pagination": {"count": 0, "total": 0}}}`))
		require.NoError(t, err)
		assert.Equal(t, 0, page.Count)
		assert.True(t, page.Oldest.IsZero())
	})

	t.Run("Pinned", func(t *testing.T) {
		page, err := ParsePoe2Posts([]byte(`{
			"data": [
				{"id": 1, "pinned": true, "createTime": "2025-01-01T00:00:00+00:00", "author": {"name": "Chris#0000", "staff": true}},
				{"id": 3, "createTime": "2026-12-11T00:00:00+00:00", "author": {"name": "Chris#0000", "staff": false}},
				{"id": 2, "createTime": "2026-12-10T00:00:00+00:00", "author": {"name": "Chris#0000", "staff": false}}
			],
			"meta": {"pagination": {"count": 3, "total": 3}}
		}`))
		require.NoError(t, err)
		assert.Equal(t, time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), page.Oldest.UTC())
		require.Len(t, page.StaffPosts, 1)
		assert.Equal(t, 1, page.StaffPosts[0].Id)

		page, err = ParsePoe2Posts([]byte(`{
			"data": [{"id": 1, "pinned": true, "createTime": "2025-01-01T00:00:00+00:00"}],
			"meta": {"pagination": {"count": 1, "total": 1}}
		}`))
		require.NoError(t, err)
		assert.True(t, page.Oldest.IsZero())
	})

	t.Run("InvalidId", func(t *testing.T) {
		page, err := ParsePoe2Posts([]byte(`{
			"data": [
				{"id": 3, "createTime": "2026-12-12T00:00:00+00:00", "author": {"name": "Chris#0000", "staff": false}},
				{"createTime": "2026-12-11T00:00:00+00:00", "author": {"name": "Chris#0000", "staff": true}},
				{"id": -1, "createTime": "2026-12-10T00:00:00+00:00", "author": {"name": "Chris#0000", "staff": true}}
			],
			"meta": {"pagination": {"count": 3, "total": 3}}
		}`))
		require.NoError(t, err)
		assert.Empty(t, page.StaffPosts)
		assert.Equal(t, []Poe2PostRef{{Id: 3, Time: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)}}, utcPoe2PostRefs(page.Posts))
		assert.Equal(t, time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), page.Oldest.UTC())

		_, err = ParsePoe2Posts([]byte(`{
			"data": [{"id": "1", "createTime": "2026-12-11T00:00:00+00:00", "author": {"name": "Chris#0000", "staff": true}}],
			"meta": {"pagination": {"count": 1, "total": 1}}
		}`))
		assert.Error(t, err)
	})

	t.Run("MistypedFields", func(t *testing.T) {
		page, err := ParsePoe2Posts([]byte(`{
			"data": [
				{"id": 1, "title": "kept", "createTime": "2026-12-11T00:00:00+00:00", "locale": 5, "tags": [{"id": 7, "title": "News"}], "author": {"name": "Chris#0000", "staff": true}, "content": []},
				{"id": 2, "title": "also kept", "createTime": "2026-12-10T00:00:00+00:00", "tags": "news", "author": {"name": "Chris#0000", "staff": true}, "content": 42}
			],
			"meta": {"pagination": {"count": 2, "total": 2}}
		}`))
		require.NoError(t, err)
		require.Len(t, page.StaffPosts, 2)
		assert.Equal(t, "kept", page.StaffPosts[0].Title)
		assert.Equal(t, "", page.StaffPosts[0].Locale)
		assert.Equal(t, "", page.StaffPosts[0].BodyHTML)
		assert.Equal(t, "News", page.StaffPosts[0].CategoryName)
		assert.Equal(t, "also kept", page.StaffPosts[1].Title)
		assert.Equal(t, "", page.StaffPosts[1].CategoryId)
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

func TestPoe2AcceptLanguage(t *testing.T) {
	assert.Equal(t, "pt-BR", poe2AcceptLanguage("pt_BR"))
	assert.Equal(t, "en-US", poe2AcceptLanguage("en_US"))
}

func TestPoe2PageCutoff(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	cutoff := now.Add(-poe2Cutoff)

	// Never indexed: the whole window.
	assert.Equal(t, cutoff, poe2PageCutoff(now, cutoff, time.Time{}))

	// Indexed recently: only the recent window.
	assert.Equal(t, now.Add(-poe2RecentWindow), poe2PageCutoff(now, cutoff, now.Add(-time.Minute)))

	// Indexed a day ago, e.g. after an outage: back to the last success, with a margin.
	assert.Equal(t, now.Add(-25*time.Hour), poe2PageCutoff(now, cutoff, now.Add(-24*time.Hour)))

	// Indexed longer ago than the window: never past the cutoff.
	assert.Equal(t, cutoff, poe2PageCutoff(now, cutoff, now.Add(-30*24*time.Hour)))
}

func utcPoe2PostRefs(refs []Poe2PostRef) []Poe2PostRef {
	var ret []Poe2PostRef
	for _, ref := range refs {
		ref.Time = ref.Time.UTC()
		ret = append(ret, ref)
	}
	return ret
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

type testPoe2APIPost struct {
	Id     int
	Time   time.Time
	Pinned bool
}

// testPoe2API serves posts newest first. Staff authored every post with an even id.
type testPoe2API struct {
	mutex sync.Mutex
	posts []testPoe2APIPost

	// locale is reported for each post. The default is pt_BR.
	locale *string

	// total overrides the reported total.
	total *int

	// overrides replace responses by offset.
	overrides map[int]func(w http.ResponseWriter)

	// beforeRequest is called with the lock held before each request is handled, with the number of
	// requests handled so far.
	beforeRequest func(api *testPoe2API, handled int)

	requests []*http.Request
}

// newTestPoe2API creates an API with ids 1 to n, n being the newest, spaced apart by spacing.
func newTestPoe2API(n int, newest time.Time, spacing time.Duration) *testPoe2API {
	api := &testPoe2API{}
	for i := 0; i < n; i++ {
		api.posts = append(api.posts, testPoe2APIPost{Id: n - i, Time: newest.Add(-time.Duration(i) * spacing)})
	}
	return api
}

// deleteAt deletes count posts starting at the given offset. The lock must be held.
func (api *testPoe2API) deleteAt(offset, count int) {
	api.posts = append(api.posts[:offset:offset], api.posts[offset+count:]...)
}

// insertNewest adds count posts newer than any existing ones. The lock must be held.
func (api *testPoe2API) insertNewest(count int) {
	var posts []testPoe2APIPost
	for i := count; i > 0; i-- {
		posts = append(posts, testPoe2APIPost{Id: api.posts[0].Id + i, Time: api.posts[0].Time.Add(time.Duration(i) * time.Second)})
	}
	api.posts = append(posts, api.posts...)
}

// StaffIds returns the ids of the staff posts not older than since, newest first.
func (api *testPoe2API) StaffIds(since time.Time) []int {
	api.mutex.Lock()
	defer api.mutex.Unlock()
	var ids []int
	for _, post := range api.posts {
		if post.Id%2 == 0 && !post.Time.Before(since) {
			ids = append(ids, post.Id)
		}
	}
	return ids
}

func (api *testPoe2API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	api.mutex.Lock()
	defer api.mutex.Unlock()

	if api.beforeRequest != nil {
		api.beforeRequest(api, len(api.requests))
	}
	api.requests = append(api.requests, r)

	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if override, ok := api.overrides[offset]; ok {
		override(w)
		return
	}

	locale := "pt_BR"
	if api.locale != nil {
		locale = *api.locale
	}
	data := []map[string]interface{}{}
	for i := offset; i < offset+limit && i < len(api.posts); i++ {
		post := api.posts[i]
		data = append(data, map[string]interface{}{
			"id":         post.Id,
			"title":      fmt.Sprintf("post %v", post.Id),
			"createTime": post.Time.Format(time.RFC3339),
			"author":     map[string]interface{}{"name": "Chris#0000", "staff": post.Id%2 == 0},
			"pinned":     post.Pinned,
			"locale":     locale,
		})
	}
	total := len(api.posts)
	if api.total != nil {
		total = *api.total
	}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"data": data,
		"meta": map[string]interface{}{"pagination": map[string]interface{}{"count": len(data), "total": total}},
	})
}

func (api *testPoe2API) Requests() []*http.Request {
	api.mutex.Lock()
	defer api.mutex.Unlock()
	return append([]*http.Request(nil), api.requests...)
}

func (api *testPoe2API) Offsets() []string {
	var offsets []string
	for _, r := range api.Requests() {
		offsets = append(offsets, r.URL.Query().Get("offset"))
	}
	return offsets
}

func testPoe2Indexer(t *testing.T, api *testPoe2API) (*Poe2Indexer, *testActivityDatabase) {
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)

	db := &testActivityDatabase{}
	indexer := newPoe2Indexer(Poe2IndexerConfiguration{Database: db})
	indexer.baseURL = server.URL
	indexer.requestInterval = time.Millisecond
	return indexer, db
}

func testPoe2Index(t *testing.T, api *testPoe2API, cutoff, pageCutoff time.Time) (*testActivityDatabase, *poe2Scan, bool, error) {
	indexer, db := testPoe2Indexer(t, api)
	scan := &poe2Scan{cutoff: cutoff, pageCutoff: pageCutoff}
	done, err := indexer.index("pt_BR", scan)
	return db, scan, done, err
}

func TestPoe2Indexer_Index(t *testing.T) {
	newest := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	window := newest.Add(-poe2Cutoff)
	nextPage := strconv.Itoa(poe2PostsPageSize - poe2PageOverlap)

	t.Run("Request", func(t *testing.T) {
		api := newTestPoe2API(4, newest, time.Hour)
		db, _, done, err := testPoe2Index(t, api, window, window)
		require.NoError(t, err)
		assert.True(t, done)
		assert.Equal(t, []int{4, 2}, db.Poe2PostIds(t))
		assert.Equal(t, "pt_BR", db.Poe2Posts(t)[4].Locale)
		requests := api.Requests()
		require.Len(t, requests, 1)
		r := requests[0]
		assert.Equal(t, "/posts", r.URL.Path)
		assert.Equal(t, "new", r.URL.Query().Get("sort"))
		assert.Equal(t, "0", r.URL.Query().Get("offset"))
		assert.Equal(t, strconv.Itoa(poe2PostsPageSize), r.URL.Query().Get("limit"))
		assert.Equal(t, "pt-BR", r.Header.Get("Accept-Language"))
		assert.Equal(t, UserAgent, r.Header.Get("User-Agent"))
	})

	t.Run("DefaultsLocale", func(t *testing.T) {
		api := newTestPoe2API(4, newest, time.Hour)
		api.locale = new(string)
		db, _, _, err := testPoe2Index(t, api, window, window)
		require.NoError(t, err)
		assert.Equal(t, "pt_BR", db.Poe2Posts(t)[4].Locale)
	})

	t.Run("StopsAtPageCutoff", func(t *testing.T) {
		api := newTestPoe2API(1000, newest, time.Hour)
		// The second page, which contains the post at the page cutoff, is the last one requested, but
		// only posts newer than the cutoff are added.
		cutoff := newest.Add(-time.Duration(poe2PostsPageSize+5) * time.Hour)
		db, _, done, err := testPoe2Index(t, api, cutoff, newest.Add(-time.Duration(poe2PostsPageSize+1)*time.Hour))
		require.NoError(t, err)
		assert.True(t, done)
		assert.Equal(t, []string{"0", nextPage}, api.Offsets())
		assert.Equal(t, api.StaffIds(cutoff), db.Poe2PostIds(t))
		assert.Len(t, db.Poe2PostIds(t), (poe2PostsPageSize+5)/2+1)
	})

	t.Run("StopsAtShortPage", func(t *testing.T) {
		api := newTestPoe2API(poe2PostsPageSize*3/2, newest, time.Hour)
		db, _, done, err := testPoe2Index(t, api, window, window)
		require.NoError(t, err)
		assert.True(t, done)
		assert.Equal(t, []string{"0", nextPage}, api.Offsets())
		assert.Equal(t, api.StaffIds(window), db.Poe2PostIds(t))
	})

	t.Run("EmptyFirstPage", func(t *testing.T) {
		api := newTestPoe2API(0, newest, time.Hour)
		db, _, done, err := testPoe2Index(t, api, window, window)
		require.NoError(t, err)
		assert.True(t, done)
		assert.Equal(t, []string{"0"}, api.Offsets())
		assert.Empty(t, db.Poe2PostIds(t))
	})

	t.Run("ShortPageWithMoreRemaining", func(t *testing.T) {
		total := 500
		api := newTestPoe2API(50, newest, time.Hour)
		api.total = &total
		_, _, done, err := testPoe2Index(t, api, window, window)
		assert.Error(t, err)
		assert.False(t, done)
	})

	t.Run("EmptyDeepPage", func(t *testing.T) {
		api := newTestPoe2API(500, newest, time.Hour)
		api.overrides = map[int]func(w http.ResponseWriter){
			poe2PostsPageSize - poe2PageOverlap: func(w http.ResponseWriter) {
				w.Write([]byte(`{"data": [], "meta": {"pagination": {"count": 0, "total": 500}}}`))
			},
		}
		db, _, done, err := testPoe2Index(t, api, window, window)
		assert.Error(t, err)
		assert.False(t, done)
		assert.Len(t, db.Poe2PostIds(t), poe2PostsPageSize/2)
	})

	t.Run("StopsAtPageLimit", func(t *testing.T) {
		limit := poe2PostsPageSize + (poe2MaxPagesPerIndex-1)*(poe2PostsPageSize-poe2PageOverlap)
		api := newTestPoe2API(limit+poe2PostsPageSize, newest, time.Minute)
		db, scan, done, err := testPoe2Index(t, api, window, window)
		require.NoError(t, err)
		assert.False(t, done)
		assert.Len(t, api.Offsets(), poe2MaxPagesPerIndex)
		assert.Equal(t, limit, scan.offset)
		assert.Len(t, db.Poe2PostIds(t), limit/2)
	})

	t.Run("PinnedOldPostDoesNotEndScan", func(t *testing.T) {
		api := newTestPoe2API(1000, newest, time.Hour)
		// A staff post pinned to the top, older than the page cutoff but within the window.
		api.posts = append([]testPoe2APIPost{{Id: 2000, Time: newest.Add(-200 * time.Hour), Pinned: true}}, api.posts...)
		cutoff := newest.Add(-250 * time.Hour)
		db, _, done, err := testPoe2Index(t, api, cutoff, newest.Add(-time.Duration(poe2PostsPageSize+1)*time.Hour))
		require.NoError(t, err)
		assert.True(t, done)
		assert.Equal(t, []string{"0", nextPage}, api.Offsets())
		assert.Contains(t, db.Poe2Posts(t), 2000)
	})

	t.Run("PinnedPostsAtPageBoundaries", func(t *testing.T) {
		api := newTestPoe2API(300, newest, time.Hour)
		// Old pinned posts at the end of the first page and the start of the second page's request.
		for _, i := range []int{poe2PostsPageSize - 1, poe2PostsPageSize - poe2PageOverlap} {
			api.posts[i].Pinned = true
			api.posts[i].Time = newest.Add(-500 * time.Hour)
		}
		expected := api.StaffIds(window)
		db, _, done, err := testPoe2Index(t, api, window, window)
		require.NoError(t, err)
		assert.True(t, done)
		assert.Equal(t, expected, db.Poe2PostIds(t))
	})

	t.Run("PinnedPostDoesNotHideShift", func(t *testing.T) {
		api := newTestPoe2API(300, newest, time.Hour)
		api.posts[poe2PostsPageSize-1].Pinned = true
		api.posts[poe2PostsPageSize-1].Time = newest.Add(-500 * time.Hour)
		api.beforeRequest = func(api *testPoe2API, handled int) {
			if handled == 1 {
				api.deleteAt(0, poe2PageOverlap+10)
			}
		}
		_, _, done, err := testPoe2Index(t, api, window, window)
		assert.Equal(t, errPoe2PostsShifted, err)
		assert.False(t, done)
	})

	t.Run("OnlyPinnedPostsAfterFirstPage", func(t *testing.T) {
		api := newTestPoe2API(300, newest, time.Hour)
		api.beforeRequest = func(api *testPoe2API, handled int) {
			if handled == 1 {
				for i := range api.posts {
					api.posts[i].Pinned = true
				}
			}
		}
		_, _, done, err := testPoe2Index(t, api, window, window)
		assert.Equal(t, errPoe2PostsShifted, err)
		assert.False(t, done)
	})

	t.Run("KeepsPartialResultsOnError", func(t *testing.T) {
		api := newTestPoe2API(300, newest, time.Hour)
		api.overrides = map[int]func(w http.ResponseWriter){
			poe2PostsPageSize - poe2PageOverlap: func(w http.ResponseWriter) { w.WriteHeader(http.StatusBadGateway) },
		}
		db, _, done, err := testPoe2Index(t, api, window, window)
		assert.Error(t, err)
		assert.False(t, done)
		assert.Equal(t, []string{"0", nextPage}, api.Offsets())
		assert.Len(t, db.Poe2PostIds(t), poe2PostsPageSize/2)
	})

	t.Run("MalformedResponse", func(t *testing.T) {
		api := newTestPoe2API(300, newest, time.Hour)
		api.overrides = map[int]func(w http.ResponseWriter){
			0: func(w http.ResponseWriter) { w.Write([]byte("<html>")) },
		}
		db, _, done, err := testPoe2Index(t, api, window, window)
		assert.Error(t, err)
		assert.False(t, done)
		assert.Empty(t, db.Poe2PostIds(t))
	})

	t.Run("DeletionsWithinOverlap", func(t *testing.T) {
		api := newTestPoe2API(300, newest, time.Hour)
		expected := api.StaffIds(window)
		api.beforeRequest = func(api *testPoe2API, handled int) {
			if handled == 1 {
				api.deleteAt(0, poe2PageOverlap-1)
			}
		}
		db, _, done, err := testPoe2Index(t, api, window, window)
		require.NoError(t, err)
		assert.True(t, done)
		assert.Equal(t, expected, db.Poe2PostIds(t))
	})

	t.Run("DeletedLastSeenPost", func(t *testing.T) {
		api := newTestPoe2API(300, newest, time.Hour)
		expected := api.StaffIds(window)
		api.beforeRequest = func(api *testPoe2API, handled int) {
			if handled == 1 {
				api.deleteAt(poe2PostsPageSize-1, 1)
			}
		}
		db, _, done, err := testPoe2Index(t, api, window, window)
		require.NoError(t, err)
		assert.True(t, done)
		// The deleted post was already indexed before it was deleted.
		assert.Equal(t, expected, db.Poe2PostIds(t))
	})

	t.Run("DeletionsBeyondOverlap", func(t *testing.T) {
		api := newTestPoe2API(300, newest, time.Hour)
		api.beforeRequest = func(api *testPoe2API, handled int) {
			if handled == 1 {
				api.deleteAt(0, poe2PageOverlap+10)
			}
		}
		db, _, done, err := testPoe2Index(t, api, window, window)
		assert.Equal(t, errPoe2PostsShifted, err)
		assert.False(t, done)
		assert.Len(t, db.Poe2PostIds(t), poe2PostsPageSize/2)
	})

	t.Run("Insertions", func(t *testing.T) {
		api := newTestPoe2API(300, newest, time.Hour)
		expected := api.StaffIds(window)
		api.beforeRequest = func(api *testPoe2API, handled int) {
			if handled == 1 || handled == 2 {
				api.insertNewest(poe2PageOverlap + 10)
			}
		}
		db, _, done, err := testPoe2Index(t, api, window, window)
		require.NoError(t, err)
		assert.True(t, done)
		// The new posts are left for the next scan, and the posts pushed onto later pages aren't
		// written twice.
		assert.Equal(t, expected, db.Poe2PostIds(t))
	})
}

func TestPoe2Indexer_IndexLocale(t *testing.T) {
	newest := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	window := newest.Add(-poe2Cutoff)

	t.Run("Success", func(t *testing.T) {
		api := newTestPoe2API(150, newest, time.Hour)
		indexer, _ := testPoe2Indexer(t, api)
		state := &poe2LocaleState{}
		require.NoError(t, indexer.indexLocale("pt_BR", state, newest))
		assert.Equal(t, newest, state.lastSuccess)
		assert.Nil(t, state.scan)
	})

	t.Run("RoutineScanStopsEarly", func(t *testing.T) {
		api := newTestPoe2API(1000, newest, time.Hour)
		indexer, _ := testPoe2Indexer(t, api)
		state := &poe2LocaleState{lastSuccess: newest.Add(-time.Minute)}
		require.NoError(t, indexer.indexLocale("pt_BR", state, newest))
		assert.Equal(t, []string{"0"}, api.Offsets())
		assert.Equal(t, newest, state.lastSuccess)
	})

	t.Run("ErrorLeavesLastSuccess", func(t *testing.T) {
		api := newTestPoe2API(150, newest, time.Minute)
		api.overrides = map[int]func(w http.ResponseWriter){
			poe2PostsPageSize - poe2PageOverlap: func(w http.ResponseWriter) { w.WriteHeader(http.StatusBadGateway) },
		}
		indexer, _ := testPoe2Indexer(t, api)
		previous := newest.Add(-24 * time.Hour)
		state := &poe2LocaleState{lastSuccess: previous}
		assert.Error(t, indexer.indexLocale("pt_BR", state, newest))
		assert.Equal(t, previous, state.lastSuccess)
		assert.Nil(t, state.scan)
		assert.Len(t, api.Offsets(), 2)
	})

	// One cycle at the page limit doesn't get through all of these.
	backlog := poe2PostsPageSize + (poe2MaxPagesPerIndex+10)*(poe2PostsPageSize-poe2PageOverlap)

	t.Run("PageLimitContinuesNextCycle", func(t *testing.T) {
		api := newTestPoe2API(backlog, newest, time.Minute)
		expected := api.StaffIds(window)
		indexer, db := testPoe2Indexer(t, api)
		state := &poe2LocaleState{}

		require.NoError(t, indexer.indexLocale("pt_BR", state, newest))
		assert.True(t, state.lastSuccess.IsZero())
		require.NotNil(t, state.scan)
		resumeAt := strconv.Itoa(state.scan.offset - poe2PageOverlap)

		require.NoError(t, indexer.indexLocale("pt_BR", state, newest.Add(2*time.Minute)))
		// The scan is complete, but only as of when it started.
		assert.Equal(t, newest, state.lastSuccess)
		assert.Nil(t, state.scan)
		assert.Equal(t, resumeAt, api.Offsets()[poe2MaxPagesPerIndex])
		assert.Equal(t, expected, db.Poe2PostIds(t))
	})

	t.Run("PageLimitWithDeletionsBetweenCycles", func(t *testing.T) {
		api := newTestPoe2API(backlog, newest, time.Minute)
		expected := api.StaffIds(window)
		indexer, db := testPoe2Indexer(t, api)
		state := &poe2LocaleState{}

		require.NoError(t, indexer.indexLocale("pt_BR", state, newest))
		require.NotNil(t, state.scan)
		api.mutex.Lock()
		api.deleteAt(10, poe2PageOverlap/2)
		api.mutex.Unlock()

		require.NoError(t, indexer.indexLocale("pt_BR", state, newest.Add(2*time.Minute)))
		assert.Equal(t, newest, state.lastSuccess)
		assert.Equal(t, expected, db.Poe2PostIds(t))
	})

	t.Run("PageLimitWithManyDeletionsBetweenCycles", func(t *testing.T) {
		api := newTestPoe2API(backlog, newest, time.Minute)
		indexer, db := testPoe2Indexer(t, api)
		state := &poe2LocaleState{}

		require.NoError(t, indexer.indexLocale("pt_BR", state, newest))
		require.NotNil(t, state.scan)
		api.mutex.Lock()
		api.deleteAt(10, poe2PageOverlap*2)
		api.mutex.Unlock()

		// The scan lost its place, so it starts over without counting as a success.
		now := newest.Add(2 * time.Minute)
		assert.Equal(t, errPoe2PostsShifted, indexer.indexLocale("pt_BR", state, now))
		assert.True(t, state.lastSuccess.IsZero())
		assert.Nil(t, state.scan)

		for i := 0; i < 3 && state.lastSuccess.IsZero(); i++ {
			now = now.Add(2 * time.Minute)
			require.NoError(t, indexer.indexLocale("pt_BR", state, now))
		}
		assert.False(t, state.lastSuccess.IsZero())
		for _, id := range api.StaffIds(window) {
			assert.Contains(t, db.Poe2Posts(t), id)
		}
	})
}

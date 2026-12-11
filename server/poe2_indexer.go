package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"
)

const (
	poe2CommunityAPIURL  = "https://pathofexile2.com/internal-api/community"
	poe2PostsPageSize    = 100
	poe2MaxPagesPerIndex = 50
	poe2PageOverlap      = 20
	poe2RequestInterval  = time.Second
	poe2CycleInterval    = time.Minute
	poe2MaxResponseBytes = 64 << 20

	poe2Cutoff         = 14 * 24 * time.Hour
	poe2RecentWindow   = 12 * time.Hour
	poe2LookbackMargin = time.Hour
)

type Poe2IndexerConfiguration struct {
	Database Database
}

// Poe2Indexer indexes staff posts from the Path of Exile 2 community forum. The forum has no
// per-account activity page, so it pages through each locale's posts, newest first.
type Poe2Indexer struct {
	configuration   Poe2IndexerConfiguration
	closeSignal     chan struct{}
	client          http.Client
	baseURL         string
	requestInterval time.Duration
}

func newPoe2Indexer(configuration Poe2IndexerConfiguration) *Poe2Indexer {
	return &Poe2Indexer{
		configuration: configuration,
		closeSignal:   make(chan struct{}),
		client: http.Client{
			Timeout: time.Second * 10,
		},
		baseURL:         poe2CommunityAPIURL,
		requestInterval: poe2RequestInterval,
	}
}

func NewPoe2Indexer(configuration Poe2IndexerConfiguration) (*Poe2Indexer, error) {
	ret := newPoe2Indexer(configuration)
	go ret.run()
	return ret, nil
}

func (indexer *Poe2Indexer) Close() {
	close(indexer.closeSignal)
}

// sleep waits for the given duration and returns false if the indexer was closed in the meantime.
func (indexer *Poe2Indexer) sleep(d time.Duration) bool {
	select {
	case <-indexer.closeSignal:
		return false
	case <-time.After(d):
		return true
	}
}

// poe2PageCutoff returns how far back to page. Until a locale has been indexed successfully, that's
// the whole cutoff window. After that, only recent pages are scanned, which keeps the request count
// per cycle low on busy forums, but never less than what was missed since the last success.
func poe2PageCutoff(now, cutoff, lastSuccess time.Time) time.Time {
	if lastSuccess.IsZero() {
		return cutoff
	}
	pageCutoff := now.Add(-poe2RecentWindow)
	if since := lastSuccess.Add(-poe2LookbackMargin); since.Before(pageCutoff) {
		pageCutoff = since
	}
	if pageCutoff.Before(cutoff) {
		pageCutoff = cutoff
	}
	return pageCutoff
}

// poe2Scan is a pass over a locale's posts, newest first, which may span several cycles if it hits
// the page limit.
type poe2Scan struct {
	start      time.Time
	cutoff     time.Time
	pageCutoff time.Time

	// offset is the offset just past the last post seen.
	offset int

	// seen holds the last unpinned posts seen, newest first. The next page is requested so that it
	// overlaps them, which verifies that no posts were skipped due to deletions shifting offsets.
	seen []Poe2PostRef
}

var errPoe2PostsShifted = errors.New("poe2 posts shifted between requests")

// continues reports whether the given page continues from the posts already seen without a gap.
func (scan *poe2Scan) continues(page *Poe2PostsPage) bool {
	if len(scan.seen) == 0 {
		return true
	}
	for _, first := range page.Posts {
		if first.Pinned {
			continue
		}
		// Either the page starts on a post already seen, or new posts pushed everything down and the
		// page starts on something newer than what was seen last.
		for _, seen := range scan.seen {
			if seen.Id == first.Id {
				return true
			}
		}
		return first.Time.After(scan.seen[len(scan.seen)-1].Time)
	}
	return false
}

type poe2LocaleState struct {
	// lastSuccess is the start time of the last completed scan. Everything posted since then, give or
	// take the lookback margin, has been indexed.
	lastSuccess time.Time

	// scan is the scan in progress, if it hit the page limit in a previous cycle.
	scan *poe2Scan
}

// indexLocale runs one cycle's worth of indexing for a locale, continuing the scan in progress if
// there is one.
func (indexer *Poe2Indexer) indexLocale(locale string, state *poe2LocaleState, now time.Time) error {
	if state.scan == nil {
		cutoff := now.Add(-poe2Cutoff)
		state.scan = &poe2Scan{
			start:      now,
			cutoff:     cutoff,
			pageCutoff: poe2PageCutoff(now, cutoff, state.lastSuccess),
		}
	}
	done, err := indexer.index(locale, state.scan)
	if err != nil {
		// Start over next cycle. Offsets of older posts shift as new posts arrive, so retrying from
		// the top is simpler than resuming, and it keeps new posts flowing if a deep page keeps failing.
		state.scan = nil
		return err
	}
	if done {
		state.lastSuccess = state.scan.start
		state.scan = nil
	}
	return nil
}

func (indexer *Poe2Indexer) run() {
	log.Info("starting poe2 indexer")

	states := map[string]*poe2LocaleState{}

	for {
		for _, locale := range Locales {
			if locale.Poe2Locale == "" {
				continue
			}
			state, ok := states[locale.Poe2Locale]
			if !ok {
				state = &poe2LocaleState{}
				states[locale.Poe2Locale] = state
			}
			if err := indexer.indexLocale(locale.Poe2Locale, state, time.Now()); err != nil {
				log.WithError(err).WithField("locale", locale.Poe2Locale).Error("error indexing poe2 posts")
			}
			if !indexer.sleep(indexer.requestInterval) {
				return
			}
		}
		if !indexer.sleep(poe2CycleInterval) {
			return
		}
	}
}

type poe2Author struct {
	UUID  string `json:"uuid"`
	Name  string `json:"name"`
	Staff bool   `json:"staff"`
}

type poe2Tag struct {
	Id    string `json:"id"`
	Title string `json:"title"`
}

type poe2APIPost struct {
	Id         int             `json:"id"`
	Pinned     bool            `json:"pinned"`
	Title      string          `json:"title"`
	Type       string          `json:"type"`
	CreateTime string          `json:"createTime"`
	Author     poe2Author      `json:"author"`
	Locale     string          `json:"locale"`
	Tags       []poe2Tag       `json:"tags"`
	Content    json.RawMessage `json:"content"`
}

type poe2Pagination struct {
	Count int `json:"count"`
	Total int `json:"total"`
}

// ParsePoe2AuthorName splits a name such as "Stacey_GGG#0000" into its username and discriminator.
// Names without a numeric discriminator, such as "Community Team", are returned as-is.
func ParsePoe2AuthorName(name string) (string, int) {
	if i := strings.LastIndexByte(name, '#'); i >= 0 {
		if n, err := strconv.Atoi(name[i+1:]); err == nil && n >= 0 {
			return name[:i], n
		}
	}
	return name, 0
}

func parsePoe2Time(s string) (time.Time, error) {
	return time.Parse(time.RFC3339, s)
}

type Poe2PostRef struct {
	Id     int
	Time   time.Time
	Pinned bool
}

type Poe2PostsPage struct {
	// Posts contains every post on the page that could be parsed, in order.
	Posts []Poe2PostRef

	// StaffPosts contains only the posts on the page that were authored by staff.
	StaffPosts []*Poe2Post

	// Count is the number of posts on the page, including non-staff posts.
	Count int

	// Total is the total number of posts available for the query. It may be zero if the response
	// didn't specify it.
	Total int

	// Oldest is the time of the oldest unpinned post on the page. It's zero if the page has no
	// unpinned posts.
	Oldest time.Time
}

// ParsePoe2Posts parses a page of posts. Individual posts that can't be parsed are logged and
// skipped so that they don't prevent the rest of the page from being indexed. If no post on a
// non-empty page can be parsed, an error is returned since the page can't be placed in time.
func ParsePoe2Posts(b []byte) (*Poe2PostsPage, error) {
	var root struct {
		Data []json.RawMessage `json:"data"`
		Meta struct {
			Pagination *poe2Pagination `json:"pagination"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, err
	}
	if root.Meta.Pagination == nil {
		return nil, fmt.Errorf("response has no pagination")
	}

	page := &Poe2PostsPage{
		Count: len(root.Data),
		Total: root.Meta.Pagination.Total,
	}
	parsed := 0
	for i, raw := range root.Data {
		var p poe2APIPost
		if err := json.Unmarshal(raw, &p); err != nil {
			// Fields of unexpected types are left empty, which is fine as long as the essential ones
			// are valid. Those are checked below.
			var typeErr *json.UnmarshalTypeError
			if !errors.As(err, &typeErr) {
				log.WithError(err).WithField("index", i).Error("unable to parse poe2 post")
				continue
			}
			log.WithError(err).WithField("id", p.Id).Warn("ignoring mistyped fields in poe2 post")
		}
		t, err := parsePoe2Time(p.CreateTime)
		if err != nil {
			log.WithFields(log.Fields{"id": p.Id, "text": p.CreateTime}).Error("unable to parse poe2 post time")
			continue
		}
		if p.Id <= 0 {
			log.WithField("id", p.Id).Error("invalid poe2 post id")
			continue
		}
		parsed++
		// Pinned posts may be out of order, so they don't indicate how far back the page goes.
		if !p.Pinned && (page.Oldest.IsZero() || t.Before(page.Oldest)) {
			page.Oldest = t
		}
		page.Posts = append(page.Posts, Poe2PostRef{Id: p.Id, Time: t, Pinned: p.Pinned})
		if p.Author.Staff {
			page.StaffPosts = append(page.StaffPosts, newPoe2Post(&p, t))
		}
	}
	if parsed == 0 && page.Count > 0 {
		return nil, fmt.Errorf("unable to parse any of the %v posts on the page", page.Count)
	}
	return page, nil
}

func newPoe2Post(p *poe2APIPost, t time.Time) *Poe2Post {
	body, err := Poe2ContentToHTML(p.Content)
	if err != nil {
		log.WithError(err).WithField("id", p.Id).Error("unable to render poe2 post content")
	}
	poster, discriminator := ParsePoe2AuthorName(p.Author.Name)
	post := &Poe2Post{
		Id:                  p.Id,
		Title:               p.Title,
		PostType:            p.Type,
		Poster:              poster,
		PosterDiscriminator: discriminator,
		PosterName:          p.Author.Name,
		PosterUUID:          p.Author.UUID,
		Time:                t,
		Locale:              p.Locale,
		BodyHTML:            body,
		URL:                 Poe2PostURL(p.Id),
	}
	if len(p.Tags) > 0 {
		post.CategoryId = p.Tags[0].Id
		post.CategoryName = p.Tags[0].Title
	}
	return post
}

// poe2AcceptLanguage converts a POE2 locale such as "pt_BR" into an Accept-Language value. The
// community API serves a separate set of posts for each locale, selected by this header.
func poe2AcceptLanguage(locale string) string {
	return strings.ReplaceAll(locale, "_", "-")
}

func (indexer *Poe2Indexer) requestPosts(locale string, offset int) (*Poe2PostsPage, error) {
	query := url.Values{}
	query.Set("sort", "new")
	query.Set("limit", strconv.Itoa(poe2PostsPageSize))
	query.Set("offset", strconv.Itoa(offset))

	req, err := http.NewRequest("GET", indexer.baseURL+"/posts?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", poe2AcceptLanguage(locale))

	resp, err := indexer.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %v", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, poe2MaxResponseBytes))
	if err != nil {
		return nil, err
	}
	return ParsePoe2Posts(body)
}

// index continues the given scan, adding staff posts newer than its cutoff, until it reaches posts
// older than its page cutoff or runs out of posts, in which case it returns true. It stops early
// without an error if it hits the page limit or the indexer is closed. Posts collected before an
// error are still added.
func (indexer *Poe2Indexer) index(locale string, scan *poe2Scan) (bool, error) {
	logger := log.WithField("locale", locale)

	activity := []Activity(nil)
	added := map[int]bool{}
	done := false
	var err error

	for pages := 0; ; {
		offset := scan.offset - len(scan.seen)
		var page *Poe2PostsPage
		page, err = indexer.requestPosts(locale, offset)
		if err != nil {
			err = fmt.Errorf("error getting poe2 posts: %w", err)
			break
		}
		if !scan.continues(page) {
			err = errPoe2PostsShifted
			break
		}

		for _, post := range page.StaffPosts {
			// Overlapping pages, and new posts pushing old ones onto the next page, cause duplicates,
			// which some databases don't allow in a single write.
			if post.Time.Before(scan.cutoff) || added[post.Id] {
				continue
			}
			if post.Locale == "" {
				post.Locale = locale
			}
			added[post.Id] = true
			activity = append(activity, post)
		}
		scan.offset = offset + page.Count
		var unpinned []Poe2PostRef
		for _, post := range page.Posts {
			if !post.Pinned {
				unpinned = append(unpinned, post)
			}
		}
		if len(unpinned) > poe2PageOverlap {
			unpinned = unpinned[len(unpinned)-poe2PageOverlap:]
		}
		scan.seen = unpinned
		pages++

		logger.WithFields(log.Fields{
			"offset": scan.offset,
			"count":  len(activity),
		}).Info("received poe2 posts")

		if !page.Oldest.IsZero() && page.Oldest.Before(scan.pageCutoff) {
			done = true
			break
		}
		if page.Count < poe2PostsPageSize {
			if page.Total > scan.offset {
				err = fmt.Errorf("received %v posts at offset %v, but there should be %v in total", page.Count, offset, page.Total)
			} else {
				done = true
			}
			break
		}
		if pages >= poe2MaxPagesPerIndex {
			logger.WithField("pages", pages).Warn("reached poe2 page limit, continuing next cycle")
			break
		}
		if !indexer.sleep(indexer.requestInterval) {
			break
		}
	}

	if len(activity) > 0 {
		if dbErr := indexer.configuration.Database.AddActivity(activity); dbErr != nil {
			return false, dbErr
		}
	}
	return done, err
}

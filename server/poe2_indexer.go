package server

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"
)

const (
	poe2StaffFeedURL     = "https://pathofexile2.com/community/staff.rss"
	poe2CommunityAPIURL  = "https://pathofexile2.com/internal-api/community"
	poe2RequestInterval  = time.Second
	poe2CycleInterval    = time.Minute
	poe2MaxResponseBytes = 16 << 20
)

type Poe2IndexerConfiguration struct {
	Database Database
}

// Poe2Indexer indexes staff posts from the Path of Exile 2 community forum. GGG publishes the latest
// staff posts for each locale as an RSS feed, so each cycle reads one feed per locale and fetches the
// full content only for posts it hasn't indexed yet.
type Poe2Indexer struct {
	configuration   Poe2IndexerConfiguration
	closeSignal     chan struct{}
	client          http.Client
	feedURL         string
	apiURL          string
	requestInterval time.Duration

	// indexed holds, per locale, the ids in that locale's feed that have been indexed. Ids that drop
	// out of the feed are forgotten, since the feed only ever shows the latest posts.
	indexed map[string]map[int]bool
}

func newPoe2Indexer(configuration Poe2IndexerConfiguration) *Poe2Indexer {
	return &Poe2Indexer{
		configuration: configuration,
		closeSignal:   make(chan struct{}),
		client: http.Client{
			Timeout: time.Second * 10,
		},
		feedURL:         poe2StaffFeedURL,
		apiURL:          poe2CommunityAPIURL,
		requestInterval: poe2RequestInterval,
		indexed:         map[string]map[int]bool{},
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

func (indexer *Poe2Indexer) run() {
	log.Info("starting poe2 indexer")

	for {
		for _, locale := range Locales {
			if locale.Poe2Locale == "" {
				continue
			}
			if err := indexer.indexLocale(locale.Poe2Locale); err != nil {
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

// indexLocale reads a locale's staff feed and indexes the posts in it that haven't been indexed yet.
// A post that fails to load is retried next cycle.
func (indexer *Poe2Indexer) indexLocale(locale string) error {
	ids, err := indexer.requestStaffFeed(locale)
	if err != nil {
		return fmt.Errorf("error getting poe2 staff feed: %w", err)
	}

	indexed := indexer.indexed[locale]
	stillIndexed := map[int]bool{}
	activity := []Activity(nil)
	var added []int
	for _, id := range ids {
		if indexed[id] {
			stillIndexed[id] = true
			continue
		}
		if !indexer.sleep(indexer.requestInterval) {
			break
		}
		post, err := indexer.requestPost(id)
		if errors.Is(err, errPoe2PostNotFound) {
			// Deleted since the feed was generated.
			stillIndexed[id] = true
			continue
		} else if err != nil {
			log.WithError(err).WithFields(log.Fields{"locale": locale, "id": id}).Error("error getting poe2 post")
			continue
		}
		if post.Locale == "" {
			post.Locale = locale
		}
		activity = append(activity, post)
		added = append(added, id)
	}

	if len(activity) > 0 {
		if err := indexer.configuration.Database.AddActivity(activity); err != nil {
			return err
		}
		log.WithFields(log.Fields{"locale": locale, "count": len(activity)}).Info("indexed poe2 posts")
	}
	for _, id := range added {
		stillIndexed[id] = true
	}
	indexer.indexed[locale] = stillIndexed
	return nil
}

func (indexer *Poe2Indexer) get(u string) ([]byte, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)

	resp, err := indexer.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, errPoe2PostNotFound
	} else if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %v", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, poe2MaxResponseBytes))
}

func (indexer *Poe2Indexer) requestStaffFeed(locale string) ([]int, error) {
	body, err := indexer.get(indexer.feedURL + "?" + url.Values{"locale": {locale}}.Encode())
	if err != nil {
		return nil, err
	}
	return ParsePoe2StaffFeed(body)
}

var errPoe2PostNotFound = errors.New("poe2 post not found")

func (indexer *Poe2Indexer) requestPost(id int) (*Poe2Post, error) {
	body, err := indexer.get(fmt.Sprintf("%v/posts/%v", indexer.apiURL, id))
	if err != nil {
		return nil, err
	}
	return ParsePoe2Post(body)
}

var poe2PostURLExpression = regexp.MustCompile(`/community/post/([0-9]+)`)

// ParsePoe2StaffFeed returns the ids of the posts in a staff RSS feed, in feed order.
func ParsePoe2StaffFeed(b []byte) ([]int, error) {
	var feed struct {
		Items []struct {
			Link string `xml:"link"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(b, &feed); err != nil {
		return nil, err
	}
	var ids []int
	for _, item := range feed.Items {
		match := poe2PostURLExpression.FindStringSubmatch(item.Link)
		if match == nil {
			log.WithField("link", item.Link).Error("unexpected poe2 staff feed link")
			continue
		}
		id, _ := strconv.Atoi(match[1])
		ids = append(ids, id)
	}
	return ids, nil
}

// ParsePoe2Post parses a single post from the community API.
func ParsePoe2Post(b []byte) (*Poe2Post, error) {
	var root struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, err
	}
	var p poe2APIPost
	if err := json.Unmarshal(root.Data, &p); err != nil {
		// Fields of unexpected types are left empty, which is fine as long as the essential ones are
		// valid. Those are checked below.
		var typeErr *json.UnmarshalTypeError
		if !errors.As(err, &typeErr) {
			return nil, err
		}
		log.WithError(err).WithField("id", p.Id).Warn("ignoring mistyped fields in poe2 post")
	}
	if p.Id <= 0 {
		return nil, fmt.Errorf("invalid poe2 post id: %v", p.Id)
	}
	t, err := parsePoe2Time(p.CreateTime)
	if err != nil {
		return nil, fmt.Errorf("unable to parse poe2 post time: %w", err)
	}
	return newPoe2Post(&p, t), nil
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

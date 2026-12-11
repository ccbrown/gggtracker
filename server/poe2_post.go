package server

import (
	"encoding/json"
	"fmt"
	"time"
)

type Poe2Post struct {
	Id                  int       `json:"id"`
	Title               string    `json:"title"`
	PostType            string    `json:"post_type"`
	CategoryId          string    `json:"category_id"`
	CategoryName        string    `json:"category_name"`
	Poster              string    `json:"poster"`
	PosterDiscriminator int       `json:"poster_discriminator"`
	PosterName          string    `json:"poster_name"`
	PosterUUID          string    `json:"poster_uuid,omitempty"`
	Time                time.Time `json:"time"`
	Locale              string    `json:"locale"`
	BodyHTML            string    `json:"body_html"`
	URL                 string    `json:"url"`
}

type poe2PostJSON Poe2Post

func (p Poe2Post) MarshalJSON() ([]byte, error) {
	return json.Marshal(&struct {
		*poe2PostJSON
		Host string `json:"host"`
	}{
		poe2PostJSON: (*poe2PostJSON)(&p),
		Host:         p.Host(),
	})
}

func (p *Poe2Post) ActivityTime() time.Time {
	return p.Time
}

func (p *Poe2Post) ActivityKey() uint32 {
	return uint32(p.Id)
}

// Host returns the localized pathofexile.com host for the post's locale. This matches the host that
// the POE2 site uses for links to account profiles.
func (p *Poe2Post) Host() string {
	for _, l := range Locales {
		if l.Poe2Locale != "" && l.Poe2Locale == p.Locale {
			return l.ForumHost()
		}
	}
	return "www.pathofexile.com"
}

// IsPoe2HelpCategory reports whether the given POE2 community category is the counterpart of the
// POE1 help forums.
func IsPoe2HelpCategory(id string) bool {
	return id == "support"
}

func Poe2PostURL(id int) string {
	return fmt.Sprintf("https://pathofexile2.com/community/post/%v", id)
}

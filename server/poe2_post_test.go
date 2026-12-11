package server

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPoe2Post_Host(t *testing.T) {
	assert.Equal(t, "www.pathofexile.com", (&Poe2Post{Locale: "en_US"}).Host())
	assert.Equal(t, "br.pathofexile.com", (&Poe2Post{Locale: "pt_BR"}).Host())
	assert.Equal(t, "jp.pathofexile.com", (&Poe2Post{Locale: "ja_JP"}).Host())
	assert.Equal(t, "www.pathofexile.com", (&Poe2Post{Locale: "ko_KR"}).Host())
}

func TestPoe2Post_CategoryURL(t *testing.T) {
	assert.Equal(t, "https://pathofexile2.com/community/announcement", (&Poe2Post{Locale: "en_US", CategoryId: "announcement"}).CategoryURL())
	assert.Equal(t, "https://pathofexile2.com/br/community/patch-notes", (&Poe2Post{Locale: "pt_BR", CategoryId: "patch-notes"}).CategoryURL())
	assert.Equal(t, "https://pathofexile2.com/jp/community/support", (&Poe2Post{Locale: "ja_JP", CategoryId: "support"}).CategoryURL())
	assert.Equal(t, "https://pathofexile2.com/community/a%2Fb", (&Poe2Post{Locale: "en_US", CategoryId: "a/b"}).CategoryURL())
	assert.Equal(t, "", (&Poe2Post{Locale: "en_US"}).CategoryURL())
}

func TestPoe2Post_MarshalJSON(t *testing.T) {
	b, err := json.Marshal(&Poe2Post{Id: 1, PosterName: "Stacey_GGG#0000", Locale: "de_DE", CategoryId: "announcement"})
	require.NoError(t, err)
	var m map[string]interface{}
	require.NoError(t, json.Unmarshal(b, &m))
	assert.Equal(t, "de.pathofexile.com", m["host"])
	assert.Equal(t, "https://pathofexile2.com/de/community/announcement", m["category_url"])
	assert.Equal(t, "Stacey_GGG#0000", m["poster_name"])
	assert.Equal(t, float64(1), m["id"])

	b, err = json.Marshal(&Poe2Post{Id: 1})
	require.NoError(t, err)
	assert.NotContains(t, string(b), "category_url")
}

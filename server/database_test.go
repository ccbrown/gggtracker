package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testDatabase(t *testing.T, db Database) {
	t.Run("ForumPosts", func(t *testing.T) {
		testDatabase_ForumPosts(t, db)
	})
	t.Run("Poe2Posts", func(t *testing.T) {
		testDatabase_Poe2Posts(t, db)
	})
}

func testDatabase_ForumPosts(t *testing.T, db Database) {
	locale := Locales[0]

	post1 := &ForumPost{
		Id:     9000,
		Poster: "Chris",
		Time:   time.Unix(1486332365, 0),
	}

	post2 := &ForumPost{
		Id:     9001,
		Poster: "Chris",
		Time:   time.Unix(1486332364, 0),
	}

	db.AddActivity([]Activity{post1, post2})

	all := func(a Activity) bool { return true }

	posts, next, err := db.Activity(locale, "", 1, all)
	require.NoError(t, err)
	require.Equal(t, 1, len(posts))
	assert.Equal(t, post1.Id, posts[0].(*ForumPost).Id)
	assert.Equal(t, post1.Poster, posts[0].(*ForumPost).Poster)
	assert.Equal(t, post1.Time.Unix(), posts[0].(*ForumPost).Time.Unix())

	posts, next, err = db.Activity(locale, next, 1, all)
	require.NoError(t, err)
	require.Equal(t, 1, len(posts))
	assert.Equal(t, post2.Id, posts[0].(*ForumPost).Id)
	assert.Equal(t, post2.Poster, posts[0].(*ForumPost).Poster)
	assert.Equal(t, post2.Time.Unix(), posts[0].(*ForumPost).Time.Unix())

	posts, _, err = db.Activity(locale, next, 1, all)
	require.NoError(t, err)
	require.Equal(t, 0, len(posts))
}

func testDatabase_Poe2Posts(t *testing.T, db Database) {
	english := Locales[0]
	var brazilian *Locale
	for _, l := range Locales {
		if l.Poe2Locale == "pt_BR" {
			brazilian = l
		}
	}
	require.NotNil(t, brazilian)

	// Same id and time as a forum post, which must not be overwritten.
	forumPost := &ForumPost{
		Id:     9100,
		Poster: "Chris",
		Time:   time.Unix(1486332465, 0),
	}
	englishPost := &Poe2Post{
		Id:                  9100,
		Title:               "Content Update",
		PostType:            "patch_notes",
		CategoryId:          "patch-notes",
		CategoryName:        "Patch Notes",
		Poster:              "Stacey_GGG",
		PosterDiscriminator: 1234,
		PosterName:          "Stacey_GGG#1234",
		PosterUUID:          "3c35bde4-bc83-4e3d-a78d-bcec8055cb0a",
		Time:                forumPost.Time,
		Locale:              "en_US",
		BodyHTML:            "<p>hi</p>",
		URL:                 Poe2PostURL(9100),
	}
	brazilianPost := &Poe2Post{
		Id:     9002,
		Title:  "Notícias",
		Poster: "Natalia_GGG",
		Time:   time.Unix(1486332466, 0),
		Locale: "pt_BR",
	}
	require.NoError(t, db.AddActivity([]Activity{forumPost, englishPost, brazilianPost}))

	all := func(a Activity) bool { return true }

	activity, _, err := db.Activity(english, "", 10, all)
	require.NoError(t, err)
	var storedForumPost *ForumPost
	var poe2Posts []*Poe2Post
	for _, a := range activity {
		switch a := a.(type) {
		case *ForumPost:
			if a.Id == forumPost.Id {
				storedForumPost = a
			}
		case *Poe2Post:
			poe2Posts = append(poe2Posts, a)
		}
	}
	require.NotNil(t, storedForumPost)
	assert.Equal(t, "Chris", storedForumPost.Poster)
	require.Len(t, poe2Posts, 1)
	assert.Equal(t, englishPost.Time.Unix(), poe2Posts[0].Time.Unix())
	poe2Posts[0].Time = englishPost.Time
	assert.Equal(t, englishPost, poe2Posts[0])

	activity, _, err = db.Activity(brazilian, "", 10, all)
	require.NoError(t, err)
	require.Len(t, activity, 1)
	assert.Equal(t, 9002, activity[0].(*Poe2Post).Id)
	assert.Equal(t, "Notícias", activity[0].(*Poe2Post).Title)
}

package app

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"unicode"
)

//go:embed topics/*.md
var topicsFS embed.FS

const maxTopicsPerPost = 3

type Topic struct {
	Slug        string
	DisplayName string
	Description string
	Keywords    []string
}

func LoadTaxonomy() []Topic {
	entries, err := fs.ReadDir(topicsFS, "topics")
	if err != nil {
		panic(fmt.Sprintf("read embedded topics: %v", err))
	}

	var topics []Topic
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}

		data, err := fs.ReadFile(topicsFS, "topics/"+entry.Name())
		if err != nil {
			panic(fmt.Sprintf("read topic %s: %v", entry.Name(), err))
		}

		slug := strings.TrimSuffix(entry.Name(), ".md")
		topic := parseTopic(slug, string(data))
		topics = append(topics, topic)
	}
	return topics
}

func parseTopic(slug, content string) Topic {
	t := Topic{Slug: slug}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			t.DisplayName = strings.TrimPrefix(line, "# ")
		} else if after, ok := strings.CutPrefix(line, "description: "); ok {
			t.Description = after
		} else if after, ok := strings.CutPrefix(line, "keywords: "); ok {
			for _, kw := range strings.Split(after, ",") {
				kw = strings.TrimSpace(kw)
				if kw != "" {
					t.Keywords = append(t.Keywords, kw)
				}
			}
		}
	}
	return t
}

// TagPost returns up to 3 topic slugs matching the content.
// If nothing matches, it returns ["other"].
func TagPost(content string, taxonomy []Topic) []string {
	lower := strings.ToLower(content)

	type scored struct {
		slug  string
		hits  int
		index int // taxonomy position for tie-breaking
	}

	var matches []scored
	for i, topic := range taxonomy {
		if topic.Slug == "other" {
			continue
		}
		hits := 0
		for _, kw := range topic.Keywords {
			if containsWord(lower, kw) {
				hits++
			}
		}
		if hits > 0 {
			matches = append(matches, scored{topic.Slug, hits, i})
		}
	}

	if len(matches) == 0 {
		return []string{"other"}
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].hits != matches[j].hits {
			return matches[i].hits > matches[j].hits
		}
		return matches[i].index < matches[j].index
	})

	n := len(matches)
	if n > maxTopicsPerPost {
		n = maxTopicsPerPost
	}
	result := make([]string, n)
	for i := 0; i < n; i++ {
		result[i] = matches[i].slug
	}
	return result
}

// GetTopic finds a topic by slug. Returns false if not found.
func GetTopic(slug string, taxonomy []Topic) (Topic, bool) {
	for _, t := range taxonomy {
		if t.Slug == slug {
			return t, true
		}
	}
	return Topic{}, false
}

// containsWord checks if word appears in text with word boundaries.
// For multi-word phrases (containing a space), uses substring match.
// For single words, verifies the characters before and after are not letters/digits.
func containsWord(text, word string) bool {
	if strings.Contains(word, " ") {
		return strings.Contains(text, word)
	}

	start := 0
	for {
		idx := strings.Index(text[start:], word)
		if idx < 0 {
			return false
		}
		idx += start

		before := idx == 0 || !isWordChar(rune(text[idx-1]))
		after := idx+len(word) >= len(text) || !isWordChar(rune(text[idx+len(word)]))
		if before && after {
			return true
		}
		start = idx + len(word)
	}
}

func isWordChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-'
}

// TagNewPost tags a post with topics and writes a placeholder classification.
// Errors are logged, never returned — tagging must not block post creation.
func (app *App) TagNewPost(postID int64, content string) {
	if len(app.Taxonomy) == 0 {
		return
	}

	topics := TagPost(content, app.Taxonomy)

	var revisionID *int64
	err := app.DB.QueryRow(`SELECT current_revision_id FROM posts WHERE id = ?`, postID).Scan(&revisionID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tagger: lookup revision for post %d: %v\n", postID, err)
		return
	}

	tx, err := app.DB.Begin()
	if err != nil {
		fmt.Fprintf(os.Stderr, "tagger: begin tx for post %d: %v\n", postID, err)
		return
	}
	defer tx.Rollback()

	for _, slug := range topics {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO post_topics (post_id, topic) VALUES (?, ?)`, postID, slug); err != nil {
			fmt.Fprintf(os.Stderr, "tagger: insert topic %q for post %d: %v\n", slug, postID, err)
			return
		}
	}

	if _, err := tx.Exec(`
		INSERT OR REPLACE INTO post_classifications
			(post_id, quality, positive_signal, confidence, classified_revision_id, classifier_version)
		VALUES (?, 'average', NULL, 0.0, ?, 'keyword-v1')
	`, postID, revisionID); err != nil {
		fmt.Fprintf(os.Stderr, "tagger: insert classification for post %d: %v\n", postID, err)
		return
	}

	if err := tx.Commit(); err != nil {
		fmt.Fprintf(os.Stderr, "tagger: commit for post %d: %v\n", postID, err)
	}
}

package app

import (
	"database/sql"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"sync"
	"time"

	openai "github.com/sashabaranov/go-openai"
)

type App struct {
	DB                 *sql.DB
	GitHubClientID     string
	GitHubClientSecret string
	BaseURL            string
	Templates          map[string]*template.Template
	RateLimiter        *IPRateLimiter
	Taxonomy           []Topic
	classifyQueue      chan ClassifyJob
	llmClient          *openai.Client
	primaryModel       string
	fallbackModel      string
	classifyError struct {
		sync.Mutex
		msg string
		at  time.Time
	}
	topicCountsCache struct {
		sync.Mutex
		counts map[string]int
		at     time.Time
	}
}

func New(db *sql.DB, githubClientID, githubClientSecret, baseURL string) *App {
	app := &App{
		DB:                 db,
		GitHubClientID:     githubClientID,
		GitHubClientSecret: githubClientSecret,
		BaseURL:            baseURL,
		Templates:          LoadTemplates(),
		RateLimiter:        NewIPRateLimiter(),
		Taxonomy:           LoadTaxonomy(),
	}

	if apiKey := os.Getenv("OPENROUTER_API_KEY"); apiKey != "" {
		app.startClassifier(apiKey)
	} else {
		fmt.Fprintf(os.Stderr, "classifier: OPENROUTER_API_KEY not set, LLM classification disabled\n")
	}

	return app
}

func (app *App) Handler() http.Handler {
	mux := http.NewServeMux()

	// Static files + uploads
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir(projectPath("static")))))
	mux.Handle("GET /uploads/", http.StripPrefix("/uploads/", http.FileServer(http.Dir(projectPath("uploads")))))

	// Auth
	mux.HandleFunc("GET /login", app.handleLogin)
	mux.HandleFunc("GET /auth/github", app.handleGitHubAuth)
	mux.HandleFunc("GET /auth/callback", app.handleGitHubCallback)
	mux.HandleFunc("POST /auth/logout", app.handleLogout)

	// Timeline + topic browse
	mux.HandleFunc("GET /", app.handleTimeline)
	mux.HandleFunc("GET /topics", app.handleTopics)
	mux.HandleFunc("GET /feed/topic/{slug}", app.handleTopicFeed)

	// Docs + read API
	mux.HandleFunc("GET /docs", app.handleDocs)
	mux.HandleFunc("GET /docs.md", app.handleDocsRaw)
	mux.HandleFunc("GET /user/{username}/md", app.handleUserMarkdown)
	mux.HandleFunc("GET /api/posts", app.handleAPIPosts)
	mux.HandleFunc("GET /api/users/{username}", app.handleAPIUser)
	mux.HandleFunc("GET /api/posts/{id}", app.handleAPIPost)
	mux.HandleFunc("GET /api/v1/feed", app.handleAPIFeed)

	// Posts
	mux.HandleFunc("GET /compose", app.requireAuth(app.handleCompose))
	mux.HandleFunc("POST /posts", app.requireAuth(app.handleCreatePost))
	mux.HandleFunc("GET /posts/{id}", app.handleViewPost)
	mux.HandleFunc("GET /posts/{id}/md", app.handlePostMarkdown)
	mux.HandleFunc("GET /posts/{id}/edit", app.requireAuth(app.handleEditPostForm))
	mux.HandleFunc("POST /posts/{id}/edit", app.requireAuth(app.handleEditPost))
	mux.HandleFunc("GET /posts/{id}/revisions", app.handlePostRevisions)
	mux.HandleFunc("GET /posts/{id}/revisions/{revision}", app.handleViewPostRevision)
	mux.HandleFunc("POST /posts/{id}/delete", app.requireAuth(app.handleDeletePost))
	mux.HandleFunc("GET /posts/{id}/raw", app.handlePostRaw)
	mux.HandleFunc("POST /posts/{id}/like", app.requireAuth(app.handleToggleLike))
	mux.HandleFunc("POST /posts/{id}/repost", app.requireAuth(app.handleToggleRepost))
	mux.HandleFunc("POST /posts/{id}/bookmark", app.requireAuth(app.handleToggleBookmark))
	mux.HandleFunc("POST /posts/{id}/feedback", app.requireAuth(app.handleSubmitFeedback))
	mux.HandleFunc("DELETE /posts/{id}/feedback", app.requireAuth(app.handleDeleteFeedback))
	mux.HandleFunc("GET /bookmarks", app.requireAuth(app.handleBookmarks))

	// Replies
	mux.HandleFunc("POST /posts/{id}/reply", app.requireAuth(app.handleCreateReply))

	// Upload + preview
	mux.HandleFunc("POST /upload", app.requireAuth(app.handleUpload))
	mux.HandleFunc("POST /preview", app.requireAuth(app.handlePreview))

	// Admin
	mux.HandleFunc("GET /admin/classifier/status", app.handleClassifierStatus)

	// Profile + follow
	mux.HandleFunc("GET /user/{username}/feed.xml", app.handleUserRSS)
	mux.HandleFunc("GET /user/{username}", app.handleProfile)
	mux.HandleFunc("POST /user/{username}/follow", app.requireAuth(app.handleToggleFollow))

	return app.withSecurityHeaders(app.withUser(app.withRateLimit(app.withCSRF(mux))))
}

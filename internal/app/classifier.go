package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/sashabaranov/go-openai/jsonschema"
)

const (
	classifyQueueSize      = 256
	defaultPrimaryModel    = "openai/gpt-oss-20b:free"
	defaultFallbackModel   = "meta-llama/llama-3.3-70b-instruct:free"
	classifyMaxTokens      = 120
	sweepInterval          = 5 * time.Minute
)

var (
	validTopics = map[string]bool{
		"llm": true, "training": true, "inference": true, "agents": true,
		"evals": true, "hardware": true, "safety": true, "multimodal": true,
		"code": true, "science": true, "data": true, "interp": true,
		"infra": true, "research": true, "career": true, "tools": true,
		"opinion": true, "show": true, "other": true,
	}
	validQuality = map[string]bool{
		"substantive": true, "average": true, "low": true,
	}
	validFlags = map[string]bool{
		"promo-hard": true, "promo-soft": true, "hype-cycle": true,
		"engagement-bait": true, "karma-farm": true, "ai-slop": true,
	}
	validPositive = map[string]bool{
		"technical-depth": true, "lesson-learned": true, "paper-share": true,
		"code-release": true, "open-question": true,
	}
)

// ClassifyJob represents a post that needs LLM classification.
type ClassifyJob struct {
	PostID     int64
	RevisionID int64
	Content    string
}

type classifyResult struct {
	Topics     []string `json:"topics"`
	Quality    string   `json:"quality"`
	Flags      []string `json:"flags"`
	Positive   string   `json:"positive"`
	Confidence float64  `json:"confidence"`
}

const classifyPrompt = `classify this post from an ai/ml builder community.

categories (pick 1-2, exact slugs): llm, training, inference, agents,
evals, hardware, safety, multimodal, code, science, data, interp, infra,
research, career, tools, opinion, show, other

quality: substantive (specific technical detail/code/data/novel insight)
| average (reasonable, no depth) | low (vague, performative, no contribution)

flags (max 2, only if clearly true): promo-hard (sales language/pricing/CTAs)
| promo-soft (own product, no technical substance) | hype-cycle (x is dead /
changes everything) | engagement-bait (rhetorical hook for replies) |
karma-farm (milestone post, no technical content) | ai-slop (fully llm-generated)

positive (one only if strongly true): technical-depth | lesson-learned |
paper-share | code-release | open-question

confidence: 0.0-1.0

post: %s`

// EnqueueClassify sends a job to the classifier queue.
// No-op if the classifier is not running.
func (app *App) EnqueueClassify(job ClassifyJob) {
	if app.classifyQueue == nil {
		return
	}
	select {
	case app.classifyQueue <- job:
	default:
		fmt.Fprintf(os.Stderr, "classifier: queue full, dropping post %d\n", job.PostID)
	}
}

func (app *App) startClassifier(apiKey string) {
	config := openai.DefaultConfig(apiKey)
	config.BaseURL = "https://openrouter.ai/api/v1"
	app.llmClient = openai.NewClientWithConfig(config)

	app.primaryModel = defaultPrimaryModel
	if m := os.Getenv("CLASSIFIER_PRIMARY_MODEL"); m != "" {
		app.primaryModel = m
	}
	app.fallbackModel = defaultFallbackModel
	if m := os.Getenv("CLASSIFIER_FALLBACK_MODEL"); m != "" {
		app.fallbackModel = m
	}

	app.classifyQueue = make(chan ClassifyJob, classifyQueueSize)
	go app.classifyWorker()
	go app.classifySweepLoop()
}

func (app *App) classifyWorker() {
	for job := range app.classifyQueue {
		app.processClassifyJob(job)
	}
}

func (app *App) processClassifyJob(job ClassifyJob) {
	defer func() {
		if r := recover(); r != nil {
			msg := fmt.Sprintf("post %d: panic: %v", job.PostID, r)
			fmt.Fprintf(os.Stderr, "classifier: %s\n", msg)
			app.setClassifyError(msg)
		}
	}()

	// Check if this job is still current — skip if the post has been
	// edited since this job was enqueued (a newer job will follow).
	var currentRevID int64
	if err := app.DB.QueryRow(`SELECT current_revision_id FROM posts WHERE id = ?`, job.PostID).Scan(&currentRevID); err != nil {
		msg := fmt.Sprintf("post %d: lookup revision: %v", job.PostID, err)
		fmt.Fprintf(os.Stderr, "classifier: %s\n", msg)
		return
	}
	if currentRevID != job.RevisionID {
		return // stale job, a newer one is queued or will be
	}

	result, model, err := app.tryClassify(job.Content)
	if err != nil {
		if isRateLimited(err) {
			app.EnqueueClassify(job)
			return
		}
		msg := fmt.Sprintf("post %d: %v", job.PostID, err)
		fmt.Fprintf(os.Stderr, "classifier: %s\n", msg)
		app.setClassifyError(msg)
		return
	}

	if err := app.writeClassification(job.PostID, job.RevisionID, result, model); err != nil {
		msg := fmt.Sprintf("post %d: write: %v", job.PostID, err)
		fmt.Fprintf(os.Stderr, "classifier: %s\n", msg)
		app.setClassifyError(msg)
	}
}

func (app *App) tryClassify(content string) (*classifyResult, string, error) {
	result, err := app.callWithRetry(content, app.primaryModel)
	if err == nil {
		return result, app.primaryModel, nil
	}
	if isRateLimited(err) {
		return nil, "", err
	}
	// Primary failed with non-429 → try fallback
	result, err = app.callWithRetry(content, app.fallbackModel)
	if err == nil {
		return result, app.fallbackModel, nil
	}
	return nil, "", err
}

func (app *App) callWithRetry(content, model string) (*classifyResult, error) {
	result, err := app.callOpenRouter(content, model)
	if err == nil {
		return result, nil
	}
	if !isRateLimited(err) {
		return nil, err
	}
	time.Sleep(60 * time.Second)
	return app.callOpenRouter(content, model)
}

var classifySchema = &jsonschema.Definition{
	Type: jsonschema.Object,
	Properties: map[string]jsonschema.Definition{
		"topics": {
			Type:  jsonschema.Array,
			Items: &jsonschema.Definition{Type: jsonschema.String},
		},
		"quality": {
			Type: jsonschema.String,
			Enum: []string{"substantive", "average", "low"},
		},
		"flags": {
			Type:  jsonschema.Array,
			Items: &jsonschema.Definition{Type: jsonschema.String},
		},
		"positive": {
			Type: jsonschema.String,
		},
		"confidence": {
			Type: jsonschema.Number,
		},
	},
	Required:             []string{"topics", "quality", "flags", "confidence"},
	AdditionalProperties: false,
}

func (app *App) callOpenRouter(content, model string) (*classifyResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	resp, err := app.llmClient.CreateChatCompletion(ctx, openai.ChatCompletionRequest{
		Model:     model,
		MaxTokens: classifyMaxTokens,
		ResponseFormat: &openai.ChatCompletionResponseFormat{
			Type: openai.ChatCompletionResponseFormatTypeJSONSchema,
			JSONSchema: &openai.ChatCompletionResponseFormatJSONSchema{
				Name:   "classification",
				Strict: true,
				Schema: classifySchema,
			},
		},
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleUser, Content: fmt.Sprintf(classifyPrompt, content)},
		},
	})
	if err != nil {
		return nil, err
	}

	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("no choices in response")
	}

	var result classifyResult
	if err := json.Unmarshal([]byte(resp.Choices[0].Message.Content), &result); err != nil {
		return nil, fmt.Errorf("parse classification: %w", err)
	}
	return &result, nil
}

func isRateLimited(err error) bool {
	var apiErr *openai.APIError
	if errors.As(err, &apiErr) && apiErr.HTTPStatusCode == http.StatusTooManyRequests {
		return true
	}
	var reqErr *openai.RequestError
	if errors.As(err, &reqErr) && reqErr.HTTPStatusCode == http.StatusTooManyRequests {
		return true
	}
	return false
}

func (app *App) writeClassification(postID, revisionID int64, result *classifyResult, model string) error {
	// Validate
	if !validQuality[result.Quality] {
		return fmt.Errorf("invalid quality %q", result.Quality)
	}

	var topics []string
	for _, t := range result.Topics {
		if validTopics[t] && len(topics) < 2 {
			topics = append(topics, t)
		}
	}
	if len(topics) == 0 {
		return fmt.Errorf("no valid topics in response")
	}

	var flags []string
	for _, f := range result.Flags {
		if validFlags[f] && len(flags) < 2 {
			flags = append(flags, f)
		}
	}

	var posSignal *string
	if validPositive[result.Positive] {
		posSignal = &result.Positive
	}

	confidence := result.Confidence
	if confidence < 0 {
		confidence = 0
	}
	if confidence > 1 {
		confidence = 1
	}

	tx, err := app.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Final stale check inside the tx: if the revision has advanced
	// since we started classifying, abort.
	var currentRevID int64
	if err := tx.QueryRow(`SELECT current_revision_id FROM posts WHERE id = ?`, postID).Scan(&currentRevID); err != nil {
		return fmt.Errorf("lookup revision: %w", err)
	}
	if currentRevID != revisionID {
		return nil // stale — a newer classification will follow
	}

	if _, err := tx.Exec(`DELETE FROM post_topics WHERE post_id = ?`, postID); err != nil {
		return err
	}
	for _, topic := range topics {
		if _, err := tx.Exec(`INSERT INTO post_topics (post_id, topic) VALUES (?, ?)`, postID, topic); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`DELETE FROM post_flags WHERE post_id = ?`, postID); err != nil {
		return err
	}
	for _, flag := range flags {
		if _, err := tx.Exec(`INSERT INTO post_flags (post_id, flag) VALUES (?, ?)`, postID, flag); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`
		INSERT OR REPLACE INTO post_classifications
			(post_id, quality, positive_signal, confidence, classified_revision_id, classifier_version)
		VALUES (?, ?, ?, ?, ?, ?)
	`, postID, result.Quality, posSignal, confidence, revisionID, model); err != nil {
		return err
	}

	return tx.Commit()
}

func (app *App) classifySweepLoop() {
	app.classifySweep()
	for {
		time.Sleep(sweepInterval)
		app.classifySweep()
	}
}

func (app *App) classifySweep() {
	rows, err := app.DB.Query(`
		SELECT p.id, p.content, p.current_revision_id
		FROM posts p
		LEFT JOIN post_classifications pc ON pc.post_id = p.id
		WHERE pc.post_id IS NULL
		   OR pc.confidence = 0.0
		   OR pc.classified_revision_id != p.current_revision_id
		ORDER BY p.created_at DESC
	`)
	if err != nil {
		fmt.Fprintf(os.Stderr, "classifier: sweep query: %v\n", err)
		return
	}
	defer rows.Close()

	var count int
	for rows.Next() {
		var id, revID int64
		var content string
		if err := rows.Scan(&id, &content, &revID); err != nil {
			fmt.Fprintf(os.Stderr, "classifier: sweep scan: %v\n", err)
			continue
		}
		app.EnqueueClassify(ClassifyJob{PostID: id, RevisionID: revID, Content: content})
		count++
	}
	if count > 0 {
		fmt.Fprintf(os.Stderr, "classifier: sweep enqueued %d posts\n", count)
	}
}

func (app *App) setClassifyError(msg string) {
	app.classifyError.Lock()
	app.classifyError.msg = msg
	app.classifyError.at = time.Now()
	app.classifyError.Unlock()
}

func (app *App) handleClassifierStatus(w http.ResponseWriter, r *http.Request) {
	var queueDepth int
	if app.classifyQueue != nil {
		queueDepth = len(app.classifyQueue)
	}

	var classifiedToday int
	app.DB.QueryRow(`
		SELECT COUNT(*) FROM post_classifications
		WHERE classified_at >= date('now') AND classifier_version != 'keyword-v1'
	`).Scan(&classifiedToday)

	var staleCount int
	app.DB.QueryRow(`
		SELECT COUNT(*) FROM posts p
		LEFT JOIN post_classifications pc ON pc.post_id = p.id
		WHERE pc.post_id IS NULL
		   OR pc.confidence = 0.0
		   OR pc.classified_revision_id != p.current_revision_id
	`).Scan(&staleCount)

	app.classifyError.Lock()
	lastErr := app.classifyError.msg
	lastErrAt := app.classifyError.at
	app.classifyError.Unlock()

	status := map[string]any{
		"queue_depth":      queueDepth,
		"classified_today": classifiedToday,
		"stale_count":      staleCount,
		"last_error":       lastErr,
	}
	if !lastErrAt.IsZero() {
		status["last_error_at"] = lastErrAt.Format(time.RFC3339)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(status)
}

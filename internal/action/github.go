package action

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// GitHub talks to api.github.com with the Actions token.
type GitHub struct {
	Token string
	Repo  string
	HTTP  *http.Client
	// API is the API root. Empty means https://api.github.com. Tests point it at a fake.
	API string
}

type comment struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
	User struct {
		Login string `json:"login"`
	} `json:"user"`
}

type pull struct {
	Number int `json:"number"`
	Base   struct {
		SHA string `json:"sha"`
	} `json:"base"`
	Head struct {
		SHA string `json:"sha"`
	} `json:"head"`
}

// PostComment creates an issue or pull request comment.
func (g *GitHub) PostComment(ctx context.Context, number int, body string) error {
	return g.do(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/issues/%d/comments", g.Repo, number), map[string]string{"body": body}, nil)
}

// UpdateComment replaces the body of an issue or pull request comment.
func (g *GitHub) UpdateComment(ctx context.Context, id int64, body string) error {
	return g.do(ctx, http.MethodPatch, fmt.Sprintf("/repos/%s/issues/comments/%d", g.Repo, id), map[string]string{"body": body}, nil)
}

// ListComments returns the first page of comments, oldest first.
func (g *GitHub) ListComments(ctx context.Context, number int) ([]comment, error) {
	var comments []comment
	err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/issues/%d/comments?per_page=100", g.Repo, number), nil, &comments)
	return comments, err
}

// GetPull loads the base and head SHAs for a pull request.
func (g *GitHub) GetPull(ctx context.Context, number int) (pull, error) {
	var pr pull
	err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%d", g.Repo, number), nil, &pr)
	return pr, err
}

// Check is what a check run shows. Round is stored in the check run's
// external_id: only the comment for the current round can be answered.
type Check struct {
	Conclusion string
	Title      string
	Summary    string
	// Text is the markdown on the check's details page.
	Text  string
	Round string
}

type checkRequest struct {
	Name       string `json:"name"`
	HeadSHA    string `json:"head_sha"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion,omitempty"`
	ExternalID string `json:"external_id"`
	Output     struct {
		Title   string `json:"title"`
		Summary string `json:"summary"`
		Text    string `json:"text,omitempty"`
	} `json:"output"`
}

// checkRun is the part of a check run response shipquiz reads.
type checkRun struct {
	ID         int64  `json:"id"`
	HTMLURL    string `json:"html_url"`
	ExternalID string `json:"external_id"`
}

// CreateCheck opens a completed check run.
func (g *GitHub) CreateCheck(ctx context.Context, headSHA string, check Check) (checkRun, error) {
	body := checkBody(headSHA, check)
	var created checkRun
	if err := g.do(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/check-runs", g.Repo), body, &created); err != nil {
		if check.Conclusion == "action_required" {
			body.Conclusion = "failure"
			if err2 := g.do(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/check-runs", g.Repo), body, &created); err2 == nil {
				return created, nil
			}
		}
		return checkRun{}, err
	}
	return created, nil
}

// UpdateCheck replaces what an existing check run shows.
func (g *GitHub) UpdateCheck(ctx context.Context, id int64, headSHA string, check Check) error {
	return g.do(ctx, http.MethodPatch, fmt.Sprintf("/repos/%s/check-runs/%d", g.Repo, id), checkBody(headSHA, check), nil)
}

// GetCheck loads a check run.
func (g *GitHub) GetCheck(ctx context.Context, id int64) (checkRun, error) {
	var run checkRun
	err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/check-runs/%d", g.Repo, id), nil, &run)
	return run, err
}

func checkBody(headSHA string, check Check) checkRequest {
	var body checkRequest
	body.Name = "shipquiz"
	body.HeadSHA = headSHA
	body.Status = "completed"
	body.Conclusion = check.Conclusion
	body.ExternalID = check.Round
	body.Output.Title = check.Title
	body.Output.Summary = check.Summary
	body.Output.Text = check.Text
	return body
}

func (g *GitHub) do(ctx context.Context, method, path string, in any, out any) error {
	var payload io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(raw)
	}
	api := g.API
	if api == "" {
		api = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(api, "/")+path, payload)
	if err != nil {
		return err
	}
	req.Header.Set("authorization", "Bearer "+g.Token)
	req.Header.Set("accept", "application/vnd.github+json")
	req.Header.Set("x-github-api-version", "2022-11-28")
	req.Header.Set("user-agent", "shipquiz")
	if in != nil {
		req.Header.Set("content-type", "application/json")
	}
	client := g.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 400 {
			msg = msg[:400]
		}
		return fmt.Errorf("github %s %s returned %d: %s", method, path, res.StatusCode, msg)
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

package gameserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"bematchservice/internal/match"
)

type Client struct {
	base string
	http *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{
		base: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		http: &http.Client{
			Timeout:   3 * time.Second,
			Transport: otelhttp.NewTransport(http.DefaultTransport),
		},
	}
}

type allocateRequest struct {
	MatchID string `json:"match_id"`
	Region  string `json:"region"`
}

type allocateResponse struct {
	ServerID string `json:"server_id"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Token    string `json:"token"`
	Error    string `json:"error"`
}

type releaseRequest struct {
	ServerID string `json:"server_id"`
}

func (c *Client) Allocate(ctx context.Context, matchID uuid.UUID, region string) (match.Assignment, error) {
	if c == nil || c.base == "" {
		return match.Assignment{}, fmt.Errorf("allocator url is not configured")
	}
	body, err := json.Marshal(allocateRequest{MatchID: matchID.String(), Region: region})
	if err != nil {
		return match.Assignment{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/allocate", strings.NewReader(string(body)))
	if err != nil {
		return match.Assignment{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return match.Assignment{}, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var out allocateResponse
	_ = json.Unmarshal(raw, &out)
	if res.StatusCode >= 300 {
		msg := out.Error
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		if msg == "" {
			msg = res.Status
		}
		return match.Assignment{}, fmt.Errorf("allocate failed: %s", msg)
	}
	return match.Assignment{
		ServerID: out.ServerID,
		Host:     out.Host,
		Port:     out.Port,
		Token:    out.Token,
	}, nil
}

func (c *Client) Release(ctx context.Context, serverID string) error {
	if c == nil || c.base == "" || serverID == "" {
		return nil
	}
	body, err := json.Marshal(releaseRequest{ServerID: serverID})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/release", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
		return fmt.Errorf("release failed: %s", strings.TrimSpace(string(raw)))
	}
	return nil
}

package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/Septrum101/lightsailMon/internal/httpclient"
	"github.com/Septrum101/lightsailMon/internal/notify"
)

// cli retries failed sends with backoff, waiting as long as Telegram asks
// after a 429.
var cli = notify.NewClient(func(o httpclient.Options) httpclient.Options {
	o.RetryAfter = retryAfter
	return o
})

type Telegram struct {
	APIHost string
	ChatID  string
	Token   string
}

// telegramResp is the sendMessage reply. On failures ok is false; when the
// rate limit is hit, parameters says how long to wait.
type telegramResp struct {
	Ok          bool   `json:"ok"`
	Description string `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

// retryAfter returns the delay Telegram asks for on a 429, capped by the
// client's max wait time; other responses use the default backoff.
func retryAfter(resp *httpclient.Response) time.Duration {
	if resp.StatusCode != http.StatusTooManyRequests {
		return 0
	}

	rtn := decode(resp)
	if rtn.Parameters.RetryAfter <= 0 {
		return 0
	}
	return time.Duration(rtn.Parameters.RetryAfter) * time.Second
}

// decode reads a sendMessage reply; a body that isn't JSON reads as a failure.
func decode(resp *httpclient.Response) telegramResp {
	var rtn telegramResp
	_ = json.Unmarshal(resp.Body(), &rtn)
	return rtn
}

func (t *Telegram) Send(ctx context.Context, title string, content string) error {
	api := fmt.Sprintf("https://%s/bot%s/sendMessage", t.APIHost, t.Token)

	resp, err := cli.PostJSON(ctx, api, map[string]any{
		"chat_id": t.ChatID,
		"text": fmt.Sprintf("#LightsailMon\nNode: %s\n%s",
			title,
			content,
		),
	})
	if err != nil {
		// The client leaves the URL out of the error, and the URL carries
		// the token.
		return err
	}

	rtn := decode(resp)
	if rtn.Ok {
		return nil
	}
	if rtn.Description != "" {
		return fmt.Errorf("[Telegram] %s", rtn.Description)
	}
	return fmt.Errorf("[Telegram] unexpected response (HTTP %d): %s", resp.StatusCode, resp.Text())
}

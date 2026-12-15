package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/go-resty/resty/v2"

	"github.com/Septrum101/lightsailMon/internal/httpclient"
	"github.com/Septrum101/lightsailMon/internal/notify"
)

// cli retries failed sends with backoff, waiting as long as Telegram asks
// after a 429.
var cli = notify.NewClient().SetRetryAfter(retryAfter)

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
func retryAfter(_ *resty.Client, resp *resty.Response) (time.Duration, error) {
	if resp.StatusCode() != http.StatusTooManyRequests {
		return 0, nil
	}

	rtn := decode(resp)
	if rtn.Parameters.RetryAfter <= 0 {
		return 0, nil
	}
	return time.Duration(rtn.Parameters.RetryAfter) * time.Second, nil
}

// decode reads a sendMessage reply; a body that isn't JSON reads as a failure.
func decode(resp *resty.Response) telegramResp {
	var rtn telegramResp
	_ = json.Unmarshal(resp.Body(), &rtn)
	return rtn
}

func (t *Telegram) Send(ctx context.Context, title string, content string) error {
	api := fmt.Sprintf("https://%s/bot%s/sendMessage", t.APIHost, t.Token)

	resp, err := cli.R().SetContext(ctx).SetBody(map[string]any{
		"chat_id": t.ChatID,
		"text": fmt.Sprintf("#LightsailMon\nNode: %s\n%s",
			title,
			content,
		),
	}).Post(api)
	if err != nil {
		// The error names the URL it failed on, and the URL carries the token.
		return httpclient.WithoutURL(err)
	}

	rtn := decode(resp)
	if rtn.Ok {
		return nil
	}
	if rtn.Description != "" {
		return fmt.Errorf("[Telegram] %s", rtn.Description)
	}
	return fmt.Errorf("[Telegram] unexpected response (HTTP %d): %s", resp.StatusCode(), resp.String())
}

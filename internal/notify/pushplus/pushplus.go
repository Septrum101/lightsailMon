package pushplus

import (
	"context"
	"fmt"

	"github.com/Septrum101/lightsailMon/internal/notify"
)

// cli retries failed sends with backoff.
var cli = notify.NewClient()

// PushPlus sends notifications through pushplus.plus.
type PushPlus struct {
	Token string
}

type response struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data string `json:"data"`
}

func (p *PushPlus) Send(ctx context.Context, title string, content string) error {
	const api = "https://www.pushplus.plus/send/"

	resp, err := cli.PostJSON(ctx, api, map[string]string{
		"token":   p.Token,
		"title":   title,
		"content": content,
	})
	if err != nil {
		return err
	}

	// Only a success in JSON is the API's answer; v is left alone otherwise,
	// which is what makes the body speak below.
	rtn := &response{}
	_ = resp.JSON(rtn)

	switch rtn.Code {
	case 200:
		return nil
	case 0:
		// Not the API's JSON: the body says what went wrong.
		return fmt.Errorf("[PushPlus] %s", resp.Text())
	default:
		return fmt.Errorf("[PushPlus] %s", rtn.Msg)
	}
}

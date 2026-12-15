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

	rtn := &response{}
	resp, err := cli.R().SetContext(ctx).SetResult(rtn).SetBody(map[string]string{
		"token":   p.Token,
		"title":   title,
		"content": content,
	}).ForceContentType("application/json").Post(api)
	if err != nil {
		return err
	}

	switch rtn.Code {
	case 200:
		return nil
	case 0:
		// Not the API's JSON: the body says what went wrong.
		return fmt.Errorf("[PushPlus] %s", resp.String())
	default:
		return fmt.Errorf("[PushPlus] %s", rtn.Msg)
	}
}

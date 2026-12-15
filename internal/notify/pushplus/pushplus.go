package pushplus

import (
	"context"
	"fmt"

	"github.com/Septrum101/lightsailMon/internal/httpclient"
)

// cli retries failed sends with backoff.
var cli = httpclient.New()

type PushPlus struct {
	Token string
}

type pushPlusResp struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data string `json:"data"`
}

func (p *PushPlus) Send(_ context.Context, title string, content string) error {
	api := "https://www.pushplus.plus/send/"
	rtn := &pushPlusResp{}
	resp, err := cli.R().SetResult(rtn).SetBody(map[string]string{
		"token":   p.Token,
		"title":   title,
		"content": content,
	}).ForceContentType("application/json").Post(api)
	if err != nil {
		return err
	}

	switch rtn.Code {
	case 0:
		return fmt.Errorf("[PushPlus] %s", resp.String())
	case 200:
		return nil
	default:
		return fmt.Errorf("[PushPlus] %s", rtn.Msg)
	}
}

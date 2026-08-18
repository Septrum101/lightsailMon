package telegram

import (
	"fmt"
	"time"

	"github.com/go-resty/resty/v2"
	log "github.com/sirupsen/logrus"
)

const notifyTimeout = 10 * time.Second

var cli = resty.New().SetTimeout(notifyTimeout).SetRetryCount(3)

type Telegram struct {
	ApiHost string
	ChatID  string
	Token   string
}

func (t *Telegram) Send(title string, content string) error {
	api := fmt.Sprintf("https://%s/bot%s/sendMessage", t.ApiHost, t.Token)

	var lastErr error
	for i := 0; i < 3; i++ {
		_, lastErr = cli.R().SetBody(map[string]any{
			"chat_id": t.ChatID,
			"text": fmt.Sprintf("#LightsailMon\nNode: %s\n%s",
				title,
				content,
			),
		}).Post(api)
		if lastErr == nil {
			return nil
		}

		log.Debugf("[telegram] %v, attempt retry..(%d/3)", lastErr, i+1)
		time.Sleep(time.Second * 5)
	}

	return lastErr
}

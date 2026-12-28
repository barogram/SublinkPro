package notifications

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sublink/internal/restoremode"
)

func TestRestoreModeSkipsAsyncDispatch(t *testing.T) {
	t.Setenv(restoremode.EnvName, "1")
	oldDispatchers := asyncDispatchers
	t.Cleanup(func() { asyncDispatchers = oldDispatchers })
	called := make(chan struct{}, 1)
	asyncDispatchers = []AsyncDispatcher{func(string, Payload) { called <- struct{}{} }}
	Publish("task.speed_test_completed", Payload{Title: "测速完成"})
	drainSSENotifier()
	select {
	case <-called:
		t.Fatal("restore mode dispatched external notification")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestRestoreModeSkipsWebhookAndTelegramDelivery(t *testing.T) {
	setupNotificationTestDB(t)
	t.Setenv(restoremode.EnvName, "1")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	if _, err := CreateWebhookConfig(&WebhookConfig{
		Name: "restore-test", URL: server.URL, Method: http.MethodPost, Enabled: true,
		EventKeys: []string{"task.speed_test_completed"},
	}); err != nil {
		t.Fatal(err)
	}
	TriggerWebhook("task.speed_test_completed", Payload{Title: "测速完成"})
	if requests.Load() != 0 {
		t.Fatal("restore mode sent a webhook request")
	}
	if err := TestWebhook(t.Context(), &WebhookConfig{URL: server.URL, Method: http.MethodPost}); err == nil || !strings.Contains(err.Error(), "恢复模式") {
		t.Fatalf("TestWebhook error = %v", err)
	}

	oldSender := telegramSender
	t.Cleanup(func() { telegramSender = oldSender })
	telegramSent := make(chan struct{}, 1)
	telegramSender = func(string, Payload) { telegramSent <- struct{}{} }
	TriggerTelegram("task.speed_test_completed", Payload{Title: "测速完成"})
	select {
	case <-telegramSent:
		t.Fatal("restore mode sent a Telegram notification")
	case <-time.After(50 * time.Millisecond):
	}
}

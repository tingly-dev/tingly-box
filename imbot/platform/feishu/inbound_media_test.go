package feishu

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

func larkEvent(msgType, content string) *larkim.P2MessageReceiveV1 {
	s := func(v string) *string { return &v }
	return &larkim.P2MessageReceiveV1{Event: &larkim.P2MessageReceiveV1Data{
		Sender: &larkim.EventSender{SenderId: &larkim.UserId{OpenId: s("ou_1")}},
		Message: &larkim.EventMessage{
			MessageId: s("om_1"), ChatId: s("oc_1"), ChatType: s("p2p"),
			MessageType: s(msgType), Content: s(content),
		},
	}}
}

// An image, file or rich-text message arrives as attachments that name the
// resource key and the message, never as its raw JSON for text.
func TestInboundMediaIsAttachmentsNotRawJSON(t *testing.T) {
	bot := &Bot{BaseBot: core.NewBaseBot(&core.Config{}), domain: DomainFeishu}

	msg := bot.convertLarkMessageToCore(larkEvent("image", `{"image_key":"img_v3_abc"}`))
	mc, ok := msg.Content.(*core.MediaContent)
	require.True(t, ok, "an image is media, not text: %#v", msg.Content)
	require.Len(t, mc.Media, 1)
	require.Equal(t, "image", mc.Media[0].Type)
	require.Equal(t, "om_1", mc.Media[0].Raw[rawMessageID])
	require.Equal(t, "img_v3_abc", mc.Media[0].Raw[rawResourceKey])
	require.Equal(t, "image", mc.Media[0].Raw[rawResourceType])

	msg = bot.convertLarkMessageToCore(larkEvent("file", `{"file_key":"file_v3_def","file_name":"report.pdf"}`))
	mc = msg.Content.(*core.MediaContent)
	require.Equal(t, "report.pdf", mc.Media[0].Filename)
	require.Equal(t, "application/pdf", mc.Media[0].MimeType)
	require.Equal(t, "file", mc.Media[0].Raw[rawResourceType])

	msg = bot.convertLarkMessageToCore(larkEvent("post", `{"title":"Bug","content":[[{"tag":"text","text":"see "},{"tag":"a","text":"link","href":"x"}],[{"tag":"img","image_key":"img_v3_post"}]]}`))
	mc = msg.Content.(*core.MediaContent)
	require.Equal(t, "Bug\nsee link", mc.Caption)
	require.Len(t, mc.Media, 1)
	require.Equal(t, "img_v3_post", mc.Media[0].Raw[rawResourceKey])

	msg = bot.convertLarkMessageToCore(larkEvent("post", `{"zh_cn":{"title":"","content":[[{"tag":"text","text":"plain post"}]]}}`))
	require.Equal(t, "plain post", msg.Content.(*core.TextContent).Text)

	msg = bot.convertLarkMessageToCore(larkEvent("sticker", `{"file_key":"stk"}`))
	require.Equal(t, "system", msg.Content.ContentType(), "an unreadable type is unsupported, not its JSON")

	msg = bot.convertLarkMessageToCore(larkEvent("text", `{"text":"hello"}`))
	require.Equal(t, "hello", msg.Content.(*core.TextContent).Text)
}

// DownloadMedia fetches a key through the message-resource API with the
// tenant token, and reports the API's refusal.
func TestDownloadMediaUsesTheMessageResourceAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test-token","expire":7200}`)
		case "/open-apis/im/v1/messages/om_1/resources/file_v3_def":
			require.Equal(t, "Bearer test-token", r.Header.Get("Authorization"))
			require.Equal(t, "file", r.URL.Query().Get("type"))
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", `attachment; filename="report.pdf"`)
			fmt.Fprint(w, "%PDF-1.4")
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"code":234003,"msg":"File not in msg."}`)
		}
	}))
	defer server.Close()
	client, _ := buildIMService("id", "secret", server.URL)
	bot := &Bot{BaseBot: core.NewBaseBot(&core.Config{}), client: client, domain: DomainFeishu}

	got, err := bot.DownloadMedia(context.Background(), resourceAttachment("document", "file_v3_def", "report.pdf", "om_1"))
	require.NoError(t, err)
	body, _ := io.ReadAll(got.Body)
	require.Equal(t, "%PDF-1.4", string(body))
	require.Equal(t, "application/pdf", got.MimeType)
	require.Equal(t, "report.pdf", got.Filename)

	_, err = bot.DownloadMedia(context.Background(), resourceAttachment("image", "img_gone", "", "om_1"))
	require.ErrorContains(t, err, "File not in msg")

	_, err = bot.DownloadMedia(context.Background(), core.MediaAttachment{URL: "https://example.com/a.png"})
	require.ErrorIs(t, err, core.ErrMediaUseURL)
}

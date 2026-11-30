package telegram

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestHandleRequestReportsChatFailure(t *testing.T) {
	for _, partial := range []string{"", "已生成的部分回复"} {
		t.Run(partial, func(t *testing.T) {
			s, rt := newStreamTest(t)
			upstreamErr := errors.New("upstream failed: TOKEN=synthetic-credential")
			var chats int
			ch := &Channel{client: s.client, handler: Callbacks{OnChat: func(_ context.Context, _ Request, emit func(string) error) (Response, error) {
				chats++
				if err := emit(partial); err != nil {
					return Response{}, err
				}
				return Response{}, upstreamErr
			}}}
			if err := ch.handleRequest(context.Background(), Request{ChatID: 42, UserID: 7, Text: "prompt"}); !errors.Is(err, upstreamErr) {
				t.Fatalf("handleRequest returned %v, want upstream error", err)
			}
			if chats != 1 {
				t.Fatalf("chat calls=%d, want one generation attempt", chats)
			}
			var notices, deletes, partialEdits int
			for _, call := range rt.calls {
				text := call.values.Get("text")
				switch {
				case strings.HasSuffix(call.method, "sendMessage"):
					if text == "生成失败，请稍后重试。" {
						notices++
					} else if text != streamPlaceholder {
						t.Fatalf("unexpected outbound message %q", text)
					}
				case strings.HasSuffix(call.method, "deleteMessage"):
					deletes++
				case strings.HasSuffix(call.method, "editMessageText"):
					if partial == "" || text != partial {
						t.Fatalf("partial reply changed to %q", text)
					}
					partialEdits++
				}
			}
			if notices != 1 {
				t.Errorf("failure notices=%d, want one fixed sanitized notice", notices)
			}
			if partial == "" && deletes != 1 {
				t.Errorf("placeholder deletes=%d, want one", deletes)
			}
			if partial != "" && (deletes != 0 || partialEdits != 1) {
				t.Errorf("partial reply: deletes=%d, edits=%d, want preserved reply", deletes, partialEdits)
			}
		})
	}
}

func TestHandleRequestCancellationDoesNotReportChatFailure(t *testing.T) {
	for _, test := range []struct {
		name   string
		cancel bool
		err    error
	}{
		{name: "stopped generation", err: errors.Join(errors.New("generation stopped"), context.Canceled)},
		{name: "service canceled", cancel: true, err: context.Canceled},
		{name: "service canceled with upstream error", cancel: true, err: errors.New("upstream disconnected")},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, rt := newStreamTest(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ch := &Channel{client: s.client, handler: Callbacks{OnChat: func(context.Context, Request, func(string) error) (Response, error) {
				if test.cancel {
					cancel()
				}
				return Response{}, test.err
			}}}
			if err := ch.handleRequest(ctx, Request{ChatID: 42, UserID: 7, Text: "prompt"}); !errors.Is(err, test.err) {
				t.Fatalf("handleRequest returned %v, want generation error", err)
			}
			if len(rt.calls) != 2 || !strings.HasSuffix(rt.calls[0].method, "sendMessage") || rt.calls[0].values.Get("text") != streamPlaceholder || !strings.HasSuffix(rt.calls[1].method, "deleteMessage") {
				t.Fatalf("cancellation should only clean up placeholder: %#v", rt.calls)
			}
		})
	}
}

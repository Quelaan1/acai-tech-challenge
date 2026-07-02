package chat

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/acai-travel/tech-challenge/internal/chat/model"
	. "github.com/acai-travel/tech-challenge/internal/chat/testing"
	"github.com/acai-travel/tech-challenge/internal/pb"
	"github.com/google/go-cmp/cmp"
	"github.com/twitchtv/twirp"
	"google.golang.org/protobuf/testing/protocmp"
)

// fakeAssistant is a test double for the Assistant interface. It returns
// canned title/reply values (or errors) and counts calls. Counters are atomic
// because StartConversation invokes Title and Reply concurrently.
type fakeAssistant struct {
	title, reply           string
	titleErr, replyErr     error
	titlePanic, replyPanic bool
	titleCalls             atomic.Int32
	replyCalls             atomic.Int32
}

func (f *fakeAssistant) Title(context.Context, *model.Conversation) (string, error) {
	f.titleCalls.Add(1)
	if f.titlePanic {
		panic("title boom")
	}
	return f.title, f.titleErr
}

func (f *fakeAssistant) Reply(context.Context, *model.Conversation) (string, error) {
	f.replyCalls.Add(1)
	if f.replyPanic {
		panic("reply boom")
	}
	return f.reply, f.replyErr
}

func TestServer_DescribeConversation(t *testing.T) {
	ctx := context.Background()
	srv := NewServer(model.New(ConnectMongo()), nil)

	t.Run("describe existing conversation", WithFixture(func(t *testing.T, f *Fixture) {
		c := f.CreateConversation()

		out, err := srv.DescribeConversation(ctx, &pb.DescribeConversationRequest{ConversationId: c.ID.Hex()})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		got, want := out.GetConversation(), c.Proto()
		if !cmp.Equal(got, want, protocmp.Transform()) {
			t.Errorf("DescribeConversation() mismatch (-got +want):\n%s", cmp.Diff(got, want, protocmp.Transform()))
		}
	}))

	t.Run("describe non existing conversation should return 404", WithFixture(func(t *testing.T, f *Fixture) {
		_, err := srv.DescribeConversation(ctx, &pb.DescribeConversationRequest{ConversationId: "08a59244257c872c5943e2a2"})
		if err == nil {
			t.Fatal("expected error for non-existing conversation, got nil")
		}

		if te, ok := err.(twirp.Error); !ok || te.Code() != twirp.NotFound {
			t.Fatalf("expected twirp.NotFound error, got %v", err)
		}
	}))
}

func TestServer_StartConversation(t *testing.T) {
	ctx := context.Background()
	repo := model.New(ConnectMongo())

	// cleanup removes a conversation created during a subtest so tests stay
	// isolated from one another.
	cleanup := func(t *testing.T, id string) {
		t.Cleanup(func() {
			if id == "" {
				return
			}
			if err := repo.DeleteConversation(ctx, id); err != nil {
				t.Logf("failed to clean up conversation %s: %v", id, err)
			}
		})
	}

	t.Run("creates conversation, sets title, and triggers reply", func(t *testing.T) {
		assist := &fakeAssistant{title: "Weather in Barcelona", reply: "It is sunny and warm."}
		srv := NewServer(repo, assist)

		out, err := srv.StartConversation(ctx, &pb.StartConversationRequest{Message: "What is the weather like in Barcelona?"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		cleanup(t, out.GetConversationId())

		if out.GetConversationId() == "" {
			t.Error("expected a non-empty conversation id")
		}
		if out.GetTitle() != "Weather in Barcelona" {
			t.Errorf("title = %q, want %q", out.GetTitle(), "Weather in Barcelona")
		}
		if out.GetReply() != "It is sunny and warm." {
			t.Errorf("reply = %q, want %q", out.GetReply(), "It is sunny and warm.")
		}
		if n := assist.titleCalls.Load(); n != 1 {
			t.Errorf("Title called %d times, want 1", n)
		}
		if n := assist.replyCalls.Load(); n != 1 {
			t.Errorf("Reply called %d times, want 1", n)
		}

		// The conversation must be persisted with the user message followed by
		// the assistant's reply.
		desc, err := srv.DescribeConversation(ctx, &pb.DescribeConversationRequest{ConversationId: out.GetConversationId()})
		if err != nil {
			t.Fatalf("failed to read back conversation: %v", err)
		}
		conv := desc.GetConversation()
		if conv.GetTitle() != "Weather in Barcelona" {
			t.Errorf("persisted title = %q, want %q", conv.GetTitle(), "Weather in Barcelona")
		}

		msgs := conv.GetMessages()
		if len(msgs) != 2 {
			t.Fatalf("persisted %d messages, want 2", len(msgs))
		}
		if msgs[0].GetRole() != pb.Conversation_USER || msgs[0].GetContent() != "What is the weather like in Barcelona?" {
			t.Errorf("message[0] = {%v, %q}, want a USER message with the question", msgs[0].GetRole(), msgs[0].GetContent())
		}
		if msgs[1].GetRole() != pb.Conversation_ASSISTANT || msgs[1].GetContent() != "It is sunny and warm." {
			t.Errorf("message[1] = {%v, %q}, want an ASSISTANT message with the reply", msgs[1].GetRole(), msgs[1].GetContent())
		}
	})

	t.Run("rejects an empty message without calling the assistant", func(t *testing.T) {
		assist := &fakeAssistant{}
		srv := NewServer(repo, assist)

		_, err := srv.StartConversation(ctx, &pb.StartConversationRequest{Message: "   "})
		if te, ok := err.(twirp.Error); !ok || te.Code() != twirp.InvalidArgument {
			t.Fatalf("expected twirp.InvalidArgument, got %v", err)
		}
		if assist.titleCalls.Load() != 0 || assist.replyCalls.Load() != 0 {
			t.Error("assistant must not be called for an empty message")
		}
	})

	t.Run("title failure is non-fatal and falls back to the default", func(t *testing.T) {
		assist := &fakeAssistant{titleErr: errors.New("title model unavailable"), reply: "Here is your answer."}
		srv := NewServer(repo, assist)

		out, err := srv.StartConversation(ctx, &pb.StartConversationRequest{Message: "hello"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		cleanup(t, out.GetConversationId())

		if out.GetTitle() != "Untitled conversation" {
			t.Errorf("title = %q, want the default %q", out.GetTitle(), "Untitled conversation")
		}
		if out.GetReply() != "Here is your answer." {
			t.Errorf("reply = %q, want the reply to still be produced", out.GetReply())
		}
	})

	t.Run("reply failure aborts the request", func(t *testing.T) {
		assist := &fakeAssistant{title: "Some title", replyErr: errors.New("reply model unavailable")}
		srv := NewServer(repo, assist)

		_, err := srv.StartConversation(ctx, &pb.StartConversationRequest{Message: "hello"})
		if te, ok := err.(twirp.Error); !ok || te.Code() != twirp.Internal {
			t.Fatalf("expected twirp.Internal error, got %v", err)
		}
	})

	// This one does not touch MongoDB: a panicking Reply aborts before the
	// conversation is persisted. It guards against a panic on the Title/Reply
	// goroutine crashing the whole process.
	t.Run("reply panic is contained and returns an internal error", func(t *testing.T) {
		assist := &fakeAssistant{title: "Some title", replyPanic: true}
		srv := NewServer(repo, assist)

		_, err := srv.StartConversation(ctx, &pb.StartConversationRequest{Message: "hello"})
		if te, ok := err.(twirp.Error); !ok || te.Code() != twirp.Internal {
			t.Fatalf("expected twirp.Internal error, got %v", err)
		}
	})
}

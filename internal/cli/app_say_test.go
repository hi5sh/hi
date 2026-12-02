package cli

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTeamSay(t *testing.T) {
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	channel := &fakeTeamChannel{}
	b.channel = channel
	var input string
	tries := 0
	appSayRetry = time.Millisecond
	b.lead = func(_ context.Context, conversation, text string, _ []appLeadPicture, _ func(string)) (string, error) {
		// A lead that is still starting is tried again.
		if tries++; tries == 1 {
			return "", errTeamLeadUnreachable
		}
		input = conversation + "\n" + text
		return "On it.", nil
	}

	if _, err := b.say(appSayRequest{Text: "  "}); err == nil {
		t.Fatal("an empty message was sent")
	}
	// Posted in the channel, answered in its thread, kept.
	said, err := b.say(appSayRequest{Text: "Update the docs <now>", Who: "admin", Wait: true})
	if err != nil || said.Answer != "On it." || said.Who != "admin on the machine" {
		t.Fatalf("%+v %v", said, err)
	}
	if channel.calls[0] != "post C07PAYMENTS :desktop_computer: *admin on the machine* to the lead, with hi app say:\n> Update the docs &lt;now&gt;" ||
		channel.calls[1] != "postIn C07PAYMENTS "+said.TS+" On it." {
		t.Fatalf("%q", channel.calls)
	}
	if !strings.HasPrefix(input, "say-"+said.TS+"\n[hi app say · message say:"+said.TS+" · admin on the machine") || !strings.Contains(input, "hi app task add") {
		t.Fatal(input)
	}
}

// A lead that takes long says so in the thread, once, before its answer.
func TestTeamSayWorking(t *testing.T) {
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	channel := &fakeTeamChannel{}
	b.channel = channel
	appSayWorkingAfter = 10 * time.Millisecond
	t.Cleanup(func() { appSayWorkingAfter = 2 * time.Minute })
	b.lead = func(context.Context, string, string, []appLeadPicture, func(string)) (string, error) {
		time.Sleep(100 * time.Millisecond)
		return "Done.", nil
	}
	said, err := b.say(appSayRequest{Text: "Look into it", Wait: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(channel.calls) != 3 || channel.calls[1] != "postIn C07PAYMENTS "+said.TS+" The lead is still working on this; its answer comes in this thread." || channel.calls[2] != "postIn C07PAYMENTS "+said.TS+" Done." {
		t.Fatalf("%q", channel.calls)
	}
}

// A new app's lead says hello in the thread of @hi's message about it,
// once its box answers (hi_app_from_slack.md).
func TestTeamGreet(t *testing.T) {
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	channel := &fakeTeamChannel{}
	b.channel = channel
	retry := appSayRetry
	appSayRetry = time.Millisecond
	t.Cleanup(func() { appSayRetry = retry })
	var mu sync.Mutex
	var inputs []string
	b.lead = func(_ context.Context, conversation, text string, _ []appLeadPicture, _ func(string)) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if inputs = append(inputs, conversation+"\n"+text); len(inputs) == 1 {
			return "", errTeamLeadUnreachable
		}
		return "Hello! What should we build first?", nil
	}
	for _, bad := range []appGreetRequest{{Thread: "now"}, {Thread: "1700000000.000100", Who: "<@U1>"}} {
		if err := b.greet(bad); err == nil {
			t.Fatalf("%+v was taken", bad)
		}
	}
	if err := b.greet(appGreetRequest{Thread: "1700000000.000100", Who: "U07OWNER1"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		channel.mu.Lock()
		calls := append([]string(nil), channel.calls...)
		channel.mu.Unlock()
		if len(calls) == 1 {
			if calls[0] != "postIn C07PAYMENTS 1700000000.000100 Hello! What should we build first?" {
				t.Fatalf("%q", calls)
			}
			mu.Lock()
			defer mu.Unlock()
			if !strings.HasPrefix(inputs[1], "greet-1700000000.000100\n[hi · <@U07OWNER1> just made this app") || !strings.Contains(inputs[1], "Track supplier payments") {
				t.Fatal(inputs[1])
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no hello")
}

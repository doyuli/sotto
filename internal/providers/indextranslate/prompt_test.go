package indextranslate

import (
	"fmt"
	"testing"

	"sotto/internal/languages"
	"sotto/internal/providers/internal/testhttp"
)

func TestChatPrompts(t *testing.T) {
	testhttp.CheckChatPrompts(t, "Index-Translate-35B-A3B", func(endpoint string) testhttp.ChatProvider { return Provider{Endpoint: endpoint} }, checkIndexMessages)
}

func checkIndexMessages(t *testing.T, input testhttp.PromptCase, messages []testhttp.Message) {
	t.Helper()
	if len(messages) != 1 || messages[0].Role != "user" {
		t.Fatalf("Index-Translate requires one user message: %+v", messages)
	}
	prompt := messages[0].Content
	if input.Preferences == "" {
		want := fmt.Sprintf("Translate the following text %s. Output only the translation, with no explanation.\n\n%s", input.Direction, input.Text)
		if prompt != want {
			t.Errorf("unexpected default Index-Translate prompt: %q", prompt)
		}
	} else {
		testhttp.CheckFragments(t, prompt, []string{
			languages.Names[input.Source] + "文本译为" + languages.Names[input.Target],
			"〖源文〗\n" + input.Text + "\n\n〖约束要求〗\n〖注意〗" + input.Preferences,
			"按指定的目标语言只输出译文",
		})
	}
}

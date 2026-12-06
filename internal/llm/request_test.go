package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

// 未显式配置时，请求体里不应出现 max_tokens（推理型模型会被它截断，content 为空）。
func TestChatRequestOmitsMaxTokensWhenZero(t *testing.T) {
	body, err := json.Marshal(ChatRequest{
		Model:    "m",
		Messages: []Message{{Role: "user", Content: "x"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "max_tokens") {
		t.Errorf("未配置时不应出现 max_tokens: %s", body)
	}
}

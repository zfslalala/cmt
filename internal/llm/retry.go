package llm

import (
	"errors"
	"net"
	"strings"
)

// Retryable 报告一次调用失败是否值得重试：
// 连接被重置/EOF、超时、429、5xx 都属于临时故障；鉴权失败、参数错误重试也没有意义。
func Retryable(err error) bool {
	if err == nil {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"eof", "connection reset", "connection refused", "broken pipe",
		"timeout", "tls", "no such host", "temporarily unavailable",
		"(429)", "(500)", "(502)", "(503)", "(504)",
		"请求失败(429)", "请求失败(500)", "请求失败(502)", "请求失败(503)", "请求失败(504)",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

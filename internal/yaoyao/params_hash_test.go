// 跨语言一致性校验：默认配置指纹必须与 Python 版一致（3a636a1c）。
package yaoyao

import "testing"

func TestDefaultParamsHashMatchesPython(t *testing.T) {
	got := DefaultConfig().ParamsHash()
	const want = "3a636a1c"
	if got != want {
		t.Fatalf("默认配置 params_hash 期望 %s（Python 版基准），实际 %s", want, got)
	}
}

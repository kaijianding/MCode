//go:build darwin

package accounts

import (
	"context"
	"errors"
	"os/exec"

	"mcode/internal/procattr"
)

// agyKeychainAccounts 是 agy 在钥匙串 service "gemini" 下用过的账号名。
// 1.6.1 写入 antigravity-unified；更早的版本写 antigravity。
var agyKeychainAccounts = []string{"antigravity-unified", "antigravity"}

func findAgyKeychainPassword(ctx context.Context, account string, extra ...string) ([]byte, error) {
	args := []string{"find-generic-password", "-s", "gemini", "-a", account, "-w"}
	args = append(args, extra...)
	return procattr.HideWindow(exec.CommandContext(ctx, "/usr/bin/security", args...)).Output()
}

func agyKeychainHasEntry(ctx context.Context, extra ...string) bool {
	for _, account := range agyKeychainAccounts {
		args := []string{"find-generic-password", "-s", "gemini", "-a", account}
		args = append(args, extra...)
		cmd := procattr.HideWindow(exec.CommandContext(ctx, "/usr/bin/security", args...))
		if cmd.Run() == nil {
			return true
		}
	}
	return false
}

// readSystemCredentialBytes 用 security 命令读出钥匙串条目的密码字节：
// service "gemini"，账号先 antigravity-unified 再 antigravity，-w 只打印密码本身。
// agy 用 go-keyring 写入，密码就是凭证 JSON（可能带 go-keyring-base64: 前缀），由 decodeSystemToken 解析。
func readSystemCredentialBytes(ctx context.Context) ([]byte, error) {
	for _, account := range agyKeychainAccounts {
		data, err := findAgyKeychainPassword(ctx, account)
		if err == nil {
			return data, nil
		}
	}
	return nil, errors.New("system agy credentials unavailable")
}

// systemCredentialHasEntry 只查询钥匙串条目是否存在，不读取其中的凭证内容。
func systemCredentialHasEntry(ctx context.Context) bool {
	return agyKeychainHasEntry(ctx)
}

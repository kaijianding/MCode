package store

import (
	"testing"

	"mcode/internal/locale"
)

func TestCoreErrorsEnglishStore(t *testing.T) {
	t.Cleanup(func() { locale.SetLocaleFunc(func() string { return "" }) })

	locale.SetLocaleFunc(func() string { return "en" })
	if err := RewritePathPrefix("", "relative", "/abs"); err == nil || err.Error() != "Path prefix must be an absolute path" {
		t.Errorf("en RewritePathPrefix err = %v", err)
	}
	if _, err := messageEncoderForDict(999999); err == nil || err.Error() != "zstd dictionary 999999 is not loaded" {
		t.Errorf("en messageEncoderForDict err = %v", err)
	}

	locale.SetLocaleFunc(func() string { return "zh-Hans" })
	if err := RewritePathPrefix("", "relative", "/abs"); err == nil || err.Error() != "路径前缀必须为绝对路径" {
		t.Errorf("zh-Hans RewritePathPrefix err = %v", err)
	}
	if _, err := messageEncoderForDict(999999); err == nil || err.Error() != "zstd 字典 999999 未加载" {
		t.Errorf("zh-Hans messageEncoderForDict err = %v", err)
	}
}

package backup

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"pgregory.net/rapid"
)

// TestBackupFormatRoundTripAndTamperProp 验证 F04 加密备份容器不变量：
// 1. 任意载荷大小与密码，Encrypt -> ReadHeader -> Decrypt 无损还原字节；
// 2. 任意错误密码均返回 ErrWrongPassword（仅当至少有一个数据分块或校验尾块失败）；
// 3. 任意截断或单字节篡改均返回 ErrInvalidArchive / ErrWrongPassword / ErrUnsupportedVersion，绝不静默成功或 panic。
func TestBackupFormatRoundTripAndTamperProp(t *testing.T) {
	old := frameTestParams
	frameTestParams = &Header{Time: 1, MemoryKiB: 8192, Threads: 1}
	t.Cleanup(func() { frameTestParams = old })

	rapid.Check(t, func(rt *rapid.T) {
		ctx := context.Background()
		payloadLen := rapid.SampledFrom([]int{0, 1, 17, 1024, frameChunkSize, frameChunkSize + 13}).Draw(rt, "payloadLen")
		payload := rapid.SliceOfN(rapid.Byte(), payloadLen, payloadLen).Draw(rt, "payload")
		pass := rapid.StringMatching(`[a-zA-Z0-9]{1,16}`).Draw(rt, "pass")

		var enc bytes.Buffer
		if err := Encrypt(ctx, &enc, []byte(pass), bytes.NewReader(payload)); err != nil {
			rt.Fatalf("Encrypt: %v", err)
		}
		cipherBytes := enc.Bytes()

		hdr, err := ReadHeader(bytes.NewReader(cipherBytes))
		if err != nil || hdr.Version != 1 {
			rt.Fatalf("ReadHeader: hdr=%+v err=%v", hdr, err)
		}

		var dec bytes.Buffer
		if _, err := Decrypt(ctx, &dec, []byte(pass), bytes.NewReader(cipherBytes)); err != nil {
			rt.Fatalf("Decrypt with right password: %v", err)
		}
		if !bytes.Equal(dec.Bytes(), payload) {
			rt.Fatalf("roundtrip mismatch: got %d bytes want %d", dec.Len(), len(payload))
		}

		// 错误密码必须失败
		var wrongOut bytes.Buffer
		_, wrongErr := Decrypt(ctx, &wrongOut, []byte(pass+"!"), bytes.NewReader(cipherBytes))
		if !errors.Is(wrongErr, ErrWrongPassword) {
			rt.Fatalf("wrong password err = %v, want ErrWrongPassword", wrongErr)
		}

		// 单字节比特翻转或截断绝不返回 nil 错误
		if rapid.Bool().Draw(rt, "truncate") {
			cut := rapid.IntRange(0, len(cipherBytes)-1).Draw(rt, "cut")
			var truncOut bytes.Buffer
			if _, err := Decrypt(ctx, &truncOut, []byte(pass), bytes.NewReader(cipherBytes[:cut])); err == nil {
				rt.Fatalf("truncated archive (cut=%d/%d) succeeded unexpectedly", cut, len(cipherBytes))
			}
		} else {
			pos := rapid.IntRange(0, len(cipherBytes)-1).Draw(rt, "flipPos")
			tampered := append([]byte(nil), cipherBytes...)
			tampered[pos] ^= 0x5A
			var tampOut bytes.Buffer
			if _, err := Decrypt(ctx, &tampOut, []byte(pass), bytes.NewReader(tampered)); err == nil {
				rt.Fatalf("tampered archive at byte %d succeeded unexpectedly", pos)
			}
		}
	})
}

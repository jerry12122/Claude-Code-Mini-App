package ws

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

// 前端（scripts/secret-crypto.test.cjs --write）用固定金鑰產生的密文，Go 端必須解得開：
// 這是 tweetnacl 與 golang.org/x/crypto/nacl/box 互通的跨語言檢查。
func TestSecretFixtureDecryptsFrontendCiphertext(t *testing.T) {
	raw, err := os.ReadFile("testdata/secret_fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		ServerPublicKey string `json:"server_public_key"`
		ServerSecretKey string `json:"server_secret_key"`
		Plaintext       string `json:"plaintext"`
		CPK             string `json:"client_public_key"`
		Nonce           string `json:"nonce"`
		CT              string `json:"ciphertext"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}

	freshSecrets(t)
	res, err := RequestSecret("S1", "S1", "tok", "", 300)
	if err != nil {
		t.Fatal(err)
	}
	// 把這個提示的金鑰換成 fixture 的伺服器金鑰；其餘走真正的提交路徑。
	p := secrets.prompts[res.PromptID]
	pub, _ := base64.StdEncoding.DecodeString(fx.ServerPublicKey)
	priv, _ := base64.StdEncoding.DecodeString(fx.ServerSecretKey)
	copy(p.pub[:], pub)
	copy(p.priv[:], priv)

	err = SubmitSecret("S1", res.PromptID, secretSubmission{
		ClientPublicKey: fx.CPK, Nonce: fx.Nonce, Ciphertext: fx.CT, TTLSeconds: 300,
	})
	if err != nil {
		t.Fatalf("前端產生的密文應能解開: %v", err)
	}
	var got string
	_ = SecretVault().Use("tok", func(s []byte) error { got = string(s); return nil })
	if got != fx.Plaintext {
		t.Fatalf("解密結果 %q，預期 %q", got, fx.Plaintext)
	}
}

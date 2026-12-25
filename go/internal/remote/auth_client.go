package remote

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/bytemare/opaque"
)

const (
	serverName = "hppet/host"
	viewerName = "hppet/viewer"
)

var ErrAuthentication = errors.New("密码错误或无法验证远程设备")

// ValidatePassword 按字符计数，注册与登录均使用原始输入。
func ValidatePassword(value string) error {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) < 6 {
		return errors.New("访问密码至少需要 6 个字符")
	}
	if strings.TrimSpace(value) == "" {
		return errors.New("访问密码不能全为空白字符")
	}
	return nil
}

// RFC 9807 Context binds both authentication proofs to the current TLS 1.3
// session. Probes do not reach the SDP or input path.
func channelConfig(c *tls.Conn) (*opaque.Configuration, error) {
	state := c.ConnectionState()
	if !state.HandshakeComplete || state.NegotiatedProtocol != protocol {
		return nil, ErrAuthentication
	}
	context, err := state.ExportKeyingMaterial("EXPORTER-hppet-remote-v2", nil, 32)
	if err != nil {
		return nil, err
	}
	cfg := opaque.DefaultConfiguration()
	cfg.Context = context
	return cfg, nil
}

// LoginInfo 只在双方完成身份验证后提供。绑定值用于区分同一 IP 上的不同设备注册。
type LoginInfo struct {
	Binding  [32]byte
	Locked   bool
	Account  string
	Platform string
}

func Login(c *tls.Conn, reader Reader, password []byte) error {
	return LoginDevice(c, reader, password, nil)
}

func LoginDevice(c *tls.Conn, reader Reader, password []byte, info *LoginInfo) error {
	if err := ValidatePassword(string(password)); err != nil {
		return err
	}
	cfg, err := channelConfig(c)
	if err != nil {
		return err
	}
	client, err := cfg.Client()
	if err != nil {
		return err
	}
	defer client.ClearState()
	request, err := client.GenerateKE1(password)
	if err != nil {
		return ErrAuthentication
	}
	send := json.NewEncoder(c)
	if err = send.Encode(Message{Type: "login", Proof: request.Serialize()}); err != nil {
		return err
	}
	challenge, err := reader.Next()
	if err != nil {
		return ErrAuthentication
	}
	switch challenge.Type {
	case "busy":
		return errors.New("对方正在使用远程桌面或桌面已锁定")
	case "locked":
		return errors.New("对方系统已锁定，未启用或不支持远程系统解锁")
	case "limited":
		return errors.New("尝试次数过多，请稍后再试")
	case "challenge":
	default:
		return ErrAuthentication
	}
	response, err := client.Deserialize.KE2(challenge.Proof)
	if err != nil {
		return ErrAuthentication
	}
	proof, session, export, err := client.GenerateKE3(response, []byte(viewerName), []byte(serverName))
	clear(session)
	defer clear(export)
	if err != nil {
		return ErrAuthentication
	}
	if err = send.Encode(Message{Type: "verify", Proof: proof.Serialize()}); err != nil {
		return err
	}
	ack, err := reader.Next()
	if err == nil && ack.Type == "locked" {
		return errors.New("无法确认本机锁屏会话，请检查对方桌面与 PAM 配置")
	}
	if err != nil || ack.Type != "authenticated" {
		return ErrAuthentication
	}
	if info != nil {
		*info = LoginInfo{Binding: sha256.Sum256(export), Locked: ack.Locked, Account: ack.Account, Platform: ack.Platform}
	} else if ack.Locked {
		return errors.New("请用 Windows 控制端解锁此设备")
	}
	return nil
}

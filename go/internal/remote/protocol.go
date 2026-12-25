// Package remote describes the local worker messages and hppet remote desktop v2.
package remote

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

const Port = 17444

const CanView = Available

var sourceVersion = regexp.MustCompile("^[0-9]{1,6}[.][0-9]{1,6}[.][0-9]{1,6}$")

// HostSourceURL accepts only a release version, never a URL supplied by a peer.
func HostSourceURL(version string) string {
	if !sourceVersion.MatchString(version) {
		return ""
	}
	return "https://github.com/xhaoh94/hppet/releases/download/app-v" + version + "/hppet-remote-source-" + version + ".zip"
}

// 与 TailRTC 中的枚举对应。每次连接只协商一种编码。
type Codec uint8

const (
	H264 Codec = iota
	H265
	AV1
)

var Codecs = [...]Codec{H264, H265, AV1}

// CodecFallbacks 返回以 preferred 开始、再按兼容性优先级尝试的编码器顺序。
// 首选编码不可用时，控制端可以在发起媒体协商前降级到其他本地支持的编码。
func CodecFallbacks(preferred Codec) []Codec {
	result := make([]Codec, 0, len(Codecs))
	if slices.Contains(Codecs[:], preferred) {
		result = append(result, preferred)
	}
	for _, codec := range Codecs {
		if codec != preferred {
			result = append(result, codec)
		}
	}
	return result
}

func (c Codec) String() string {
	switch c {
	case H264:
		return "H.264"
	case H265:
		return "H.265"
	case AV1:
		return "AV1"
	}
	return "未知编码"
}

type Quality struct {
	Width, Height, FPS, Mbps int
	Codec                    Codec
}

const (
	// DefaultFPS 是默认首选帧率；60 FPS 能明显改善操作跟手度和动态画面流畅度。
	DefaultFPS     = 60
	MaxVideoWidth  = 3840
	MaxVideoHeight = 2160
	MaxFrameBytes  = MaxVideoWidth * MaxVideoHeight * 3 / 2
)

var Resolutions = [...]struct {
	Width, Height int
	Label         string
}{
	{1280, 720, "720p"}, {1920, 1080, "1080p"}, {2560, 1440, "2K"}, {MaxVideoWidth, MaxVideoHeight, "4K"},
}

func (q Quality) Resolution() string {
	for _, size := range Resolutions {
		if q.Width == size.Width && q.Height == size.Height {
			return size.Label
		}
	}
	return ""
}

var FrameRates = [...]int{24, 30, 60, 120}
var Presets = []Quality{{1280, 720, 60, 3, H264}, {1920, 1080, 60, 8, H264}, {1920, 1080, 60, 15, H264}}

func (q Quality) Valid() bool {
	return q.Codec <= AV1 && q.Resolution() != "" && slices.Contains(FrameRates[:], q.FPS) && q.Mbps >= 1 && q.Mbps <= 50
}

type DevicePrefs struct {
	Platform string  `json:"platform,omitempty"`
	Quality  Quality `json:"quality,omitzero"`
	Password string  `json:"password,omitempty"`
}

type Peer struct{ ID, IP, Name string }

func IPv4(s string) string {
	a, err := netip.ParseAddr(strings.SplitN(strings.TrimSpace(s), "/", 2)[0])
	if err != nil || !a.Is4() || !a.IsGlobalUnicast() {
		return ""
	}
	return a.String()
}

// ListenScope pins automatic resumption to the explicit choice on the host.
type ListenScope struct {
	Profile, Network string
	LAN              LAN
	Control          bool
}

// Pipe traffic only. Never forward an incoming network message to this interface.
type Command struct {
	Op                                    string
	Credential                            []byte
	LAN                                   LAN
	Local                                 string
	Peers                                 []Peer
	Target                                Peer
	Quality                               Quality
	Request                               uint64
	Control                               bool
	Clipboard, Privacy, LockAfter, Unlock bool
	DeviceKey, Route                      string
	DevicePassword                        string
	Clip                                  *LocalClip
}

type Event struct {
	State, Detail  string
	Version        string
	Peer           Peer
	Request        uint64
	Control        bool
	Quality        Quality
	Platform       string
	DevicePassword string
	ClearPassword  bool
	Clip           *LocalClip
}

// Screen identifies one attached output. Only the host resolves IDs to a capture target.
type Screen struct {
	ID      uint32 `json:"id"`
	Name    string `json:"name"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Primary bool   `json:"primary,omitempty"`
	Virtual bool   `json:"virtual,omitempty"`
}

const MaxScreens = 8

type DisplayList struct {
	Screens   []Screen `json:"screens"`
	CanExtend bool     `json:"canExtend,omitempty"`
}

func (d *DisplayList) Valid() bool {
	if d == nil || len(d.Screens) == 0 || len(d.Screens) > MaxScreens {
		return false
	}
	seen := map[uint32]bool{}
	for i, s := range d.Screens {
		if s.ID == 0 || seen[s.ID] || s.Width <= 0 || s.Width > 32768 || s.Height <= 0 || s.Height > 32768 || len(s.Name) > 96 || (i == 0) != s.Primary {
			return false
		}
		seen[s.ID] = true
	}
	return true
}

// Wire messages are newline-delimited, bounded, and scoped to a single TLS connection.
type Message struct {
	Displays  *DisplayList `json:"displays,omitempty"`
	ScreenID  uint32       `json:"screenId,omitempty"`
	StreamID  uint32       `json:"streamId,omitempty"`
	Extend    bool         `json:"extend,omitempty"`
	Reason    string       `json:"reason,omitempty"`
	Version   string       `json:"version,omitempty"`
	Proof     []byte       `json:"proof,omitempty"`
	Type      string       `json:"type"`
	SDP       string       `json:"sdp,omitempty"`
	Quality   Quality      `json:"quality,omitzero"`
	Control   bool         `json:"control,omitempty"`
	Platform  string       `json:"platform,omitempty"`
	Clipboard bool         `json:"clipboard,omitempty"`
	// 被控端在 answer 中声明当前桌面环境支持的会话设置。
	PrivacySupported   bool `json:"privacySupported,omitempty"`
	LockAfterSupported bool `json:"lockAfterSupported,omitempty"`
	// Privacy 与 LockAfter 是控制端在 offer/prefs 中请求的会话选项，
	// 被控端仅在有键鼠控制权限时采纳，具体见 host.session。
	Privacy        bool       `json:"privacy,omitempty"`
	LockAfter      bool       `json:"lockAfter,omitempty"`
	Locked         bool       `json:"locked,omitempty"`
	SystemPassword []byte     `json:"systemPassword,omitempty"`
	Account        string     `json:"account,omitempty"`
	TextOnly       bool       `json:"textOnly,omitempty"`
	Block          *ClipBlock `json:"block,omitempty"`
}

type Reader struct{ *bufio.Reader }

func NewReader(r io.Reader) Reader { return Reader{bufio.NewReaderSize(r, 32*1024)} }
func (r Reader) Next() (Message, error) {
	var msg Message
	b, err := r.ReadSlice('\n')
	if err != nil {
		return msg, err
	}
	if err = json.Unmarshal(b, &msg); err != nil || msg.Type == "" || len(msg.Proof) > 1024 || len(msg.SDP) > 16384 || strings.ContainsRune(msg.SDP, 0) {
		return Message{}, errors.New("远程端返回了无效的会话数据")
	}
	return msg, nil
}

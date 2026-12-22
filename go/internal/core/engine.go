package core

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// hppetEventPrefix 是内核事件流输出行前缀（由 easytier-core --event-stdout 输出），
// 格式为 HPPET_EVENT {"instance":"...","type":"...","payload":...}。
const hppetEventPrefix = "HPPET_EVENT "

// KernelEvent 是桌面端内嵌内核通过 stdout 推送的结构化事件。
type KernelEvent struct {
	Instance string          `json:"instance"`
	Type     string          `json:"type"`
	Payload  json.RawMessage `json:"payload"`
}

// Engine 管理 EasyTier 内核进程。
type Engine struct {
	mu          sync.Mutex
	corePath    string
	cmd         *exec.Cmd
	job         any // Windows Job Object 句柄；Linux 不占
	pid         *uint32
	startedAt   *uint64
	profileID   *string
	running     bool
	logs        []string
	onLog       func(string)
	onExit      func(error)
	onEvent     func(KernelEvent)
	eventStream bool

	// Android：内核在独立 VPN 服务组件进程内运行，只保留启动中标记与参数。
	androidStarting   bool
	androidKernelVer  string
	androidFollowExit bool
}

// NewEngine 创建引擎管理器。
func NewEngine(corePath string) *Engine {
	return &Engine{corePath: corePath}
}

// SetLogHandler 注册日志回调（在读取 goroutine 中调用）。
func (e *Engine) SetLogHandler(fn func(string)) {
	e.mu.Lock()
	e.onLog = fn
	e.mu.Unlock()
}

// SetEventHandler 注册结构化内核事件回调（仅 --event-stdout 内核支持）。
func (e *Engine) SetEventHandler(fn func(KernelEvent)) {
	e.mu.Lock()
	e.onEvent = fn
	e.mu.Unlock()
}

// SetEventStream 设置启动内核时是否追加 --event-stdout。
func (e *Engine) SetEventStream(enabled bool) {
	e.mu.Lock()
	e.eventStream = enabled
	e.mu.Unlock()
}

// EventStream 返回当前是否启用内核事件流。
func (e *Engine) EventStream() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.eventStream
}

// SetExitHandler 注册进程退出回调。
func (e *Engine) SetExitHandler(fn func(error)) {
	e.mu.Lock()
	e.onExit = fn
	e.mu.Unlock()
}

// CorePath 返回当前配置的内核路径。
func (e *Engine) CorePath() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.corePath
}

// SetCorePath 更新后续启动使用的内核路径。
func (e *Engine) SetCorePath(corePath string) {
	e.mu.Lock()
	e.corePath = corePath
	e.mu.Unlock()
}

// IsRunning 报告内核是否在运行。
func (e *Engine) IsRunning() bool {
	if runtime.GOOS == "android" {
		return e.isRunningAndroid()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running
}

// Start 启动内核。
func (e *Engine) Start(p *Profile) error {
	if runtime.GOOS == "android" {
		return e.startAndroid(p)
	}
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return nil
	}
	corePath := e.corePath
	e.mu.Unlock()

	if corePath == "" {
		return fmt.Errorf("内嵌 EasyTier 内核不可用")
	}
	if _, err := os.Stat(corePath); err != nil {
		return fmt.Errorf("内核文件不可用：%w", err)
	}

	args := BuildArgs(p)
	e.mu.Lock()
	eventStream := e.eventStream
	e.mu.Unlock()
	if eventStream {
		args = append(args, "--event-stdout")
	}
	cmd := exec.Command(corePath, args...)
	cmd.Dir = dirOf(corePath)
	prepareCommand(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动内核失败：%w", err)
	}

	job := attachKillOnClose(cmd)

	e.mu.Lock()
	e.cmd = cmd
	e.job = job
	pid := uint32(cmd.Process.Pid)
	now := uint64(time.Now().UnixMilli())
	e.pid = &pid
	e.startedAt = &now
	id := p.ID
	e.profileID = &id
	e.running = true
	onLog := e.onLog
	onExit := e.onExit
	onEvent := e.onEvent
	e.mu.Unlock()

	go e.readLines(stdout, onLog, onEvent)
	go e.readLines(stderr, onLog, nil)
	go func() {
		err := cmd.Wait()
		e.mu.Lock()
		exitedCmd := e.cmd == cmd
		if exitedCmd {
			e.running = false
			e.cmd = nil
			e.pid = nil
			e.job = nil
		}
		e.mu.Unlock()
		closeKillOnClose(job)
		if exitedCmd && onExit != nil {
			onExit(err)
		}
	}()
	return nil
}

// Stop 结束内核进程。
func (e *Engine) Stop(reason string) {
	if runtime.GOOS == "android" {
		e.stopAndroid(reason)
		return
	}
	e.mu.Lock()
	cmd := e.cmd
	job := e.job
	e.cmd = nil
	e.job = nil
	e.running = false
	e.pid = nil
	e.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		closeKillOnClose(job)
		return
	}
	_ = killProcessTree(cmd, job)
	closeKillOnClose(job)
}

func (e *Engine) readLines(r interface{ Read([]byte) (int, error) }, onLog func(string), onEvent func(KernelEvent)) {
	buf := make([]byte, 0, 16*1024)
	chunk := make([]byte, 4096)
	for {
		n, err := r.Read(chunk)
		if n > 0 {
			buf = append(buf, chunk[:n]...)
			for {
				idx := indexByte(buf, '\n')
				if idx < 0 {
					break
				}
				line := string(buf[:idx])
				buf = buf[idx+1:]
				e.handleLine(line, onLog, onEvent)
			}
			if len(buf) > 64*1024 {
				e.handleLine(string(buf), onLog, onEvent)
				buf = buf[:0]
			}
		}
		if err != nil {
			if len(buf) > 0 {
				e.handleLine(string(buf), onLog, onEvent)
			}
			return
		}
	}
}

// handleLine 分流内核 stdout：HPPET_EVENT 行进结构化事件回调，其余进入日志面板。
func (e *Engine) handleLine(line string, onLog func(string), onEvent func(KernelEvent)) {
	if onEvent != nil && strings.HasPrefix(line, hppetEventPrefix) {
		var event KernelEvent
		raw := strings.TrimSpace(strings.TrimPrefix(line, hppetEventPrefix))
		if err := json.Unmarshal([]byte(raw), &event); err == nil && event.Type != "" {
			onEvent(event)
		}
		return
	}
	e.pushLog(line, onLog)
}

func (e *Engine) pushLog(line string, onLog func(string)) {
	if line == "" {
		return
	}
	e.mu.Lock()
	e.logs = append(e.logs, line)
	if len(e.logs) > 600 {
		e.logs = e.logs[len(e.logs)-600:]
	}
	e.mu.Unlock()
	if onLog != nil {
		onLog(line)
	}
}

// Logs 返回最近的日志副本。
func (e *Engine) Logs() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]string, len(e.logs))
	copy(out, e.logs)
	return out
}

// ClearLogs 清空日志。
func (e *Engine) ClearLogs() {
	e.mu.Lock()
	e.logs = nil
	e.mu.Unlock()
}

// Status 返回当前状态快照。
func (e *Engine) Status() EngineStatus {
	if runtime.GOOS == "android" {
		return e.statusAndroid()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	logs := make([]string, len(e.logs))
	copy(logs, e.logs)
	return EngineStatus{
		Running:   e.running,
		PID:       e.pid,
		StartedAt: e.startedAt,
		ProfileID: e.profileID,
		CorePath:  e.corePath,
		Logs:      logs,
	}
}

func indexByte(b []byte, c byte) int {
	for i, v := range b {
		if v == c {
			return i
		}
	}
	return -1
}

func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[:i]
		}
	}
	return "."
}

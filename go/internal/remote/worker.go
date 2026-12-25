//go:build amd64 && (windows || (linux && !android && hppet_remote))

package remote

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os/exec"
	"sync"
	"time"
)

const Available = true

type Worker struct {
	commands   chan Command
	done, stop chan struct{}
	closeOnce  sync.Once
}

func (w *Worker) Send(c Command) bool {
	select {
	case <-w.done:
		return false
	case <-w.stop:
		return false
	default:
	}
	select {
	case w.commands <- c:
		return true
	default:
		return false
	}
}

func (w *Worker) Close() {
	w.closeOnce.Do(func() { close(w.stop) })
}

func startPiped(cmd *exec.Cmd, first Command, notify func(Event)) (*Worker, error) {
	read, send, err := pipe()
	if err != nil {
		return nil, err
	}
	defer read.Close()
	receive, write, err := pipe()
	if err != nil {
		send.Close()
		return nil, err
	}
	defer write.Close()
	cmd.Stdin, cmd.Stdout = read, write
	if err = cmd.Start(); err != nil {
		receive.Close()
		send.Close()
		return nil, fmt.Errorf("启动远程组件失败 (%w)", err)
	}
	w := &Worker{commands: make(chan Command, 8), done: make(chan struct{}), stop: make(chan struct{})}
	w.Send(first)
	go func() {
		defer send.Close()
		enc := json.NewEncoder(send)
		for {
			select {
			case <-w.done:
				return
			case <-w.stop:
				return
			case c := <-w.commands:
				if enc.Encode(c) != nil {
					return
				}
			}
		}
	}()
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		defer receive.Close()
		scan := bufio.NewScanner(receive)
		scan.Buffer(nil, 1024*1024)
		for scan.Scan() {
			var ev Event
			if json.Unmarshal(scan.Bytes(), &ev) != nil {
				w.Close()
				break
			}
			notify(ev)
		}
	}()
	go func() {
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		var e error
		select {
		case e = <-exited:
		case <-w.stop:
			select {
			case <-exited:
			case <-time.After(3 * time.Second):
				cmd.Process.Kill()
				<-exited
			}
		}
		close(w.done)
		<-drained
		detail := ""
		if e != nil {
			detail = fmt.Sprintf("远程组件异常退出 (0x%08X)", uint32(cmd.ProcessState.ExitCode()))
		}
		notify(Event{State: "exit", Detail: detail})
	}()
	return w, nil
}

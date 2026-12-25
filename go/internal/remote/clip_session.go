package remote

import (
	"context"
	"errors"
)

type ClipRequest struct {
	Get, Paste bool
	Content    *LocalClip
}

type ClipClient struct {
	Out                       <-chan Message
	Requested, Waiting, Paste bool
	TextOnly                  bool
	receiver                  ClipReceiver
}

func (c *ClipClient) Close() { c.receiver.Reset() }

// 每次只能有一个主动请求。对方不能主动写主控端的剪贴板。
func (c *ClipClient) Start(ctx context.Context, req ClipRequest, write func(Message) error) error {
	if c.Requested || c.Waiting || c.Out != nil {
		return nil
	}
	if req.Get {
		c.Requested = true
		return write(Message{Type: "clip-get", TextOnly: c.TextOnly})
	}
	c.Waiting, c.Paste = true, req.Paste
	c.Out = ClipMessages(ctx, req.Content)
	return nil
}

func (c *ClipClient) Receive(msg Message, finish func(*LocalClip, bool, string)) error {
	switch {
	case c.Requested && msg.Type == "clip":
		if c.TextOnly && msg.Block != nil && msg.Block.Kind == "file" {
			return errClip
		}
		clip, err := c.receiver.Push(msg.Block)
		if err != nil {
			c.Requested = false
			finish(nil, false, "无法获取剪贴板，请检查内容、大小和权限")
		} else if clip != nil {
			c.Requested = false
			finish(clip, false, "")
		}
		return nil
	case c.Waiting && (msg.Type == "clip-ok" || msg.Type == "clip-failed"):
		paste := c.Paste
		c.Waiting, c.Paste = false, false
		if msg.Type == "clip-failed" {
			finish(nil, false, "发送失败，请检查剪贴板、文件大小和对方权限")
		} else {
			finish(nil, paste, "已发送到对方剪贴板")
		}
		return nil
	}
	return errors.New("意外的剪贴板消息")
}

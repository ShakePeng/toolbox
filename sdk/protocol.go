// Package sdk 定义宿主和官方原生插件之间的管道协议。
package sdk

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const APIVersion = 1

type Command struct {
	TraceID string          `json:"traceId,omitempty"`
	Data    json.RawMessage `json:",omitempty"`
	Action  string
	Light   bool
	Args    []string
}

type SearchResult struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
}

type Reply struct {
	Aliases  []string        `json:"aliases,omitzero"`
	Results  []SearchResult  `json:"results,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
	Busy     bool
	Settings bool
	Visible  bool
	Focused  bool
	Light    bool
	Error    string
}

// Serve 串行处理请求。标准输出只传协议消息，日志写入标准错误。
// 宿主关闭管道时返回，由插件在自己的事件循环退出。
func Serve(in io.Reader, out io.Writer, handle func(Command) Reply) error {
	enc, dec := json.NewEncoder(out), json.NewDecoder(in)
	if err := enc.Encode(APIVersion); err != nil {
		return fmt.Errorf("插件握手：%w", err)
	}
	for {
		var request Command
		err := dec.Decode(&request)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("读取宿主请求：%w", err)
		}
		if err := enc.Encode(dispatch(request, handle)); err != nil {
			return fmt.Errorf("回复宿主：%w", err)
		}
	}
}

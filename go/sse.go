package halyard

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// SSEDecoder reads frames from an event stream (spec 11).
type SSEDecoder struct {
	r      *bufio.Reader
	lastCR bool
}

// NewSSEDecoder returns a decoder reading r.
func NewSSEDecoder(r io.Reader) *SSEDecoder {
	return &SSEDecoder{r: bufio.NewReader(r)}
}

func (d *SSEDecoder) line() (string, error) {
	var sb strings.Builder
	for {
		c, err := d.r.ReadByte()
		if err != nil {
			return "", err
		}
		if d.lastCR {
			d.lastCR = false
			if c == '\n' {
				continue
			}
		}
		switch c {
		case '\r':
			d.lastCR = true
			return sb.String(), nil
		case '\n':
			return sb.String(), nil
		}
		sb.WriteByte(c)
	}
}

// Next returns the next frame. It returns io.EOF at the end of the stream;
// an unterminated last event is discarded.
func (d *SSEDecoder) Next() (*Frame, error) {
	var event string
	var data []string
	for {
		line, err := d.line()
		if err != nil {
			return nil, err
		}
		if line == "" {
			if event == "frame" && len(data) > 0 {
				joined := strings.Join(data, "\n")
				if joined != "" {
					var f Frame
					if err := json.Unmarshal([]byte(joined), &f); err != nil {
						return nil, fmt.Errorf("halyard: bad frame: %w", err)
					}
					return &f, nil
				}
			}
			event, data = "", nil
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		name, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch name {
		case "event":
			event = value
		case "data":
			data = append(data, value)
		}
	}
}

// StreamAnswer is what a client does with the status of a stream request
// (spec 11).
type StreamAnswer string

const (
	// StreamFrames reads frames from the body.
	StreamFrames StreamAnswer = "frames"
	// StreamStatic stops streaming the page, without retrying. The page has
	// no live updates and stays as fetched.
	StreamStatic StreamAnswer = "static"
	// StreamGone treats the page as gone, as a gone frame does.
	StreamGone StreamAnswer = "gone"
	// StreamRetry reconnects after a backoff.
	StreamRetry StreamAnswer = "retry"
)

// StreamStatus returns what a client does with status, the HTTP status of a
// stream request.
func StreamStatus(status int) StreamAnswer {
	switch status {
	case 200:
		return StreamFrames
	case 204:
		return StreamStatic
	case 403, 404, 410:
		return StreamGone
	}
	return StreamRetry
}

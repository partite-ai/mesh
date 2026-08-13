package sse

import (
	"bufio"
	"bytes"
	"io"
	"iter"
	"strings"
)

type Event struct {
	ID   string
	Type string
	Data string
}

// ReadEventStream creates an iterator that reads Server-Sent Events (SSE) from the provided reader.
// The returned iterator should only be read once, as it is not safe to read from the same stream concurrently.
func ReadEventStream(reader io.Reader) iter.Seq2[*Event, error] {
	// Create a buffered reader to read the stream line by line
	br := bufio.NewReader(reader)

	used := false
	return func(yield func(*Event, error) bool) {
		if used {
			yield(nil, io.EOF)
			return
		}
		used = true
		var eventID string
		var eventType string
		var dataBuffer bytes.Buffer
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				if err == io.EOF {
					return
				}
				yield(nil, err)
				return
			}
			line = line[:len(line)-1] // Remove the trailing newline character
			// Remove the trailing carriage return if present
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}

			switch {
			// If the line is empty (a blank line)
			case len(line) == 0:
				// If the data buffer is an empty string, set the data buffer and the event type buffer to the empty string and return.
				if dataBuffer.Len() == 0 {
					eventType = ""
					continue
				}

				// End of event, yield the event
				// Initialize event's type attribute to "message", its data attribute to data, its origin attribute to the serialization of the origin of the event stream's final URL (i.e., the URL after redirects), and its lastEventId attribute to the last event ID string of the event source.
				var event Event

				event.Type = "message"
				event.ID = eventID
				event.Data = dataBuffer.String()
				if event.Data[len(event.Data)-1] == '\n' {
					event.Data = event.Data[:len(event.Data)-1]
				}

				//If the event type buffer has a value other than the empty string, change the type of the newly created event to equal the value of the event type buffer.
				if eventType != "" {
					event.Type = eventType
				}

				// Set the data buffer and the event type buffer to the empty string.
				dataBuffer.Reset()
				eventType = ""

				if !yield(&event, nil) {
					return
				}
			// If the line starts with a U+003A COLON character (:)
			case line[0] == ':':
				// Ignore the line and continue to the next iteration of the loop.
				continue
			// If the line contains a U+003A COLON character (:)
			case strings.Contains(line, ":"):
				field, data, _ := strings.Cut(line, ":")
				if len(data) > 0 {
					if data[0] == ' ' {
						data = data[1:]
					}
				}

				switch field {
				case "id":
					eventID = data
				case "event":
					eventType = data
				case "data":
					dataBuffer.WriteString(data)
					dataBuffer.WriteByte('\n')
				}
			default:
				field := line
				switch field {
				case "id":
					eventID = ""
				case "event":
					eventType = ""
				case "data":
					dataBuffer.WriteByte('\n')
				}
			}
		}
	}
}

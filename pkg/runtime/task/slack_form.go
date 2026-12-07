package task

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/partite-ai/mesh/pkg/serializable"
)

const (
	slackSurfaceMessage = "message"
	slackSurfaceModal   = "modal"

	slackMessageBlockLimit = 50
	slackModalBlockLimit   = 100
)

// SlackBlockKitForm is the definition of a slack_block_kit form: the Block Kit
// blocks of the task in the state where it is open. A Slack client shows the
// blocks and completes the task from the answer of the user. It is a template:
// the overlays fill in values from the task input when the task starts.
type SlackBlockKitForm struct {
	Open *SlackBlockKitSurface `json:"open"`
}

// SlackBlockKitSurface is the blocks of a slack_block_kit form, the overlays
// that fill in values of them from the task input, and the output that each
// way to complete the task makes. Overlays is keyed by block_id, then by a
// JSON pointer into the block, and holds CEL expressions.
//
// A message form completes the task with one of its Outputs, keyed by the
// action_id of an element. A modal form has a Title, and completes the task
// with the Output of its Submit.
type SlackBlockKitSurface struct {
	Surface  string                       `json:"surface"` // "message" or "modal"
	Blocks   []json.RawMessage            `json:"blocks"`
	Overlays map[string]map[string]string `json:"overlays,omitempty"` // block_id, then JSON pointer
	Outputs  map[string]json.RawMessage   `json:"outputs,omitempty"`  // by action_id; message only
	Title    string                       `json:"title,omitempty"`    // modal only
	Submit   *SlackBlockKitSubmit         `json:"submit,omitempty"`   // modal only
}

// SlackBlockKitSubmit is the submit button of a modal form, and the output it
// completes the task with.
type SlackBlockKitSubmit struct {
	Text   string          `json:"text"`
	Output json.RawMessage `json:"output"`
}

// ParseSlackBlockKitForm reads the definition of a slack_block_kit form.
func ParseSlackBlockKitForm(definition string) (*SlackBlockKitForm, error) {
	d := json.NewDecoder(strings.NewReader(definition))
	d.DisallowUnknownFields()
	var f SlackBlockKitForm
	if err := d.Decode(&f); err != nil {
		return nil, fmt.Errorf("invalid slack_block_kit definition: %w", err)
	}
	if d.More() {
		return nil, fmt.Errorf("invalid slack_block_kit definition: more than one JSON value")
	}
	if f.Open == nil {
		return nil, fmt.Errorf("invalid slack_block_kit definition: no open surface")
	}
	return &f, nil
}

// slackModalView is a Block Kit modal view.
type slackModalView struct {
	Type   string            `json:"type"`
	Title  slackPlainText    `json:"title"`
	Submit slackPlainText    `json:"submit"`
	Blocks []json.RawMessage `json:"blocks"`
}

// slackPlainText is a Block Kit text object of type plain_text.
type slackPlainText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// SlackValidateParam returns the form field of the Slack method
// blocks.validate that checks the blocks of f, and the JSON value of the
// field. For a message form, the field is "blocks" and the value is the
// blocks as written. For a modal form, the field is "view" and the value is a
// modal view made from the title, the label of the submit button and the
// blocks as written.
func (f *SlackBlockKitForm) SlackValidateParam() (name string, value string, err error) {
	s := f.Open
	var param any
	switch s.Surface {
	case slackSurfaceMessage:
		name, param = "blocks", s.Blocks
	case slackSurfaceModal:
		if s.Title == "" {
			return "", "", fmt.Errorf(`a modal form needs "title"`)
		}
		if s.Submit == nil {
			return "", "", fmt.Errorf(`a modal form needs "submit"`)
		}
		if s.Submit.Text == "" {
			return "", "", fmt.Errorf(`a modal form needs "submit.text"`)
		}
		name, param = "view", slackModalView{
			Type:   "modal",
			Title:  slackPlainText{Type: "plain_text", Text: s.Title},
			Submit: slackPlainText{Type: "plain_text", Text: s.Submit.Text},
			Blocks: s.Blocks,
		}
	default:
		return "", "", fmt.Errorf(`surface must be "message" or "modal"`)
	}
	encoded, err := json.Marshal(param)
	if err != nil {
		return "", "", err
	}
	return name, string(encoded), nil
}

// slackElementKinds are the element types that a reference can name, and the
// kind of value each gives.
var slackElementKinds = map[string]valueKind{
	"plain_text_input":           kindString,
	"email_text_input":           kindString,
	"url_text_input":             kindString,
	"number_input":               kindNumber,
	"static_select":              kindString,
	"external_select":            kindString,
	"radio_buttons":              kindString,
	"users_select":               kindString,
	"conversations_select":       kindString,
	"channels_select":            kindString,
	"multi_static_select":        kindList,
	"multi_external_select":      kindList,
	"checkboxes":                 kindList,
	"multi_users_select":         kindList,
	"multi_conversations_select": kindList,
	"multi_channels_select":      kindList,
	"datepicker":                 kindString,
	"timepicker":                 kindString,
	"datetimepicker":             kindNumber,
}

// slackElement is an object in the blocks that has an action_id.
type slackElement struct {
	ActionID     string
	Type         string
	BlockID      string
	InInputBlock bool // the element is in a block of type "input"
}

// decodeSlackBlocks decodes each block with json.Decoder.UseNumber.
func decodeSlackBlocks(raw []json.RawMessage) ([]map[string]any, error) {
	blocks := make([]map[string]any, len(raw))
	for i, r := range raw {
		d := json.NewDecoder(bytes.NewReader(r))
		d.UseNumber()
		if err := d.Decode(&blocks[i]); err != nil || blocks[i] == nil {
			return nil, fmt.Errorf("block %d is not a JSON object", i)
		}
	}
	return blocks, nil
}

// slackElements returns the elements of the blocks, at any depth, in document
// order. The keys of an object are in sorted order.
func slackElements(blocks []map[string]any) []slackElement {
	var elements []slackElement
	for _, block := range blocks {
		blockType, _ := block["type"].(string)
		blockID, _ := block["block_id"].(string)
		walkSlackElements(block, blockID, blockType == "input", &elements)
	}
	return elements
}

func walkSlackElements(v any, blockID string, inInput bool, elements *[]slackElement) {
	switch v := v.(type) {
	case map[string]any:
		if id, ok := v["action_id"].(string); ok {
			elementType, _ := v["type"].(string)
			*elements = append(*elements, slackElement{ActionID: id, Type: elementType, BlockID: blockID, InInputBlock: inInput})
		}
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			walkSlackElements(v[k], blockID, inInput, elements)
		}
	case []any:
		for _, item := range v {
			walkSlackElements(item, blockID, inInput, elements)
		}
	}
}

// slackModalBlockTypes are the block types that Slack allows in a message and
// not in a modal.
var slackModalBlockTypes = []string{"table", "data_table", "data_visualization", "markdown"}

// slackMessageElementTypes are the element types that Slack allows in a modal
// and not in a message.
var slackMessageElementTypes = []string{"file_input", "rich_text_input"}

// ValidateSlackBlockKitForm checks the structure of a slack_block_kit form:
// the keys of its surface, its blocks, and the elements that complete the task.
// A block or element type that mesh does not know passes.
func ValidateSlackBlockKitForm(f *SlackBlockKitForm, input *serializable.TMap, output *serializable.TMap) error {
	if err := validateSlackSurface(f.Open, input, output); err != nil {
		return fmt.Errorf("open surface: %w", err)
	}
	return nil
}

func validateSlackSurface(s *SlackBlockKitSurface, input *serializable.TMap, output *serializable.TMap) error {
	modal := false
	limit := slackMessageBlockLimit
	switch s.Surface {
	case slackSurfaceMessage:
		if s.Title != "" {
			return fmt.Errorf(`a message form has no "title"`)
		}
		if s.Submit != nil {
			return fmt.Errorf(`a message form has no "submit"`)
		}
	case slackSurfaceModal:
		modal = true
		limit = slackModalBlockLimit
		if s.Outputs != nil {
			return fmt.Errorf(`a modal form has no "outputs"`)
		}
		if s.Title == "" {
			return fmt.Errorf(`a modal form needs "title"`)
		}
		if s.Submit == nil {
			return fmt.Errorf(`a modal form needs "submit"`)
		}
		if s.Submit.Text == "" {
			return fmt.Errorf(`a modal form needs "submit.text"`)
		}
	default:
		return fmt.Errorf(`surface must be "message" or "modal"`)
	}

	if len(s.Blocks) == 0 {
		return fmt.Errorf("no blocks")
	}
	if len(s.Blocks) > limit {
		return fmt.Errorf("more than %d blocks in a %s", limit, s.Surface)
	}
	blocks, err := decodeSlackBlocks(s.Blocks)
	if err != nil {
		return err
	}
	blockIDs := map[string]bool{}
	for i, block := range blocks {
		blockType, ok := block["type"].(string)
		if !ok || blockType == "" {
			return fmt.Errorf("block %d has no type", i)
		}
		if modal && slices.Contains(slackModalBlockTypes, blockType) {
			return fmt.Errorf("a %q block cannot be in a modal", blockType)
		}
		if id, ok := block["block_id"].(string); ok {
			if blockIDs[id] {
				return fmt.Errorf("block_id %q is used more than once", id)
			}
			blockIDs[id] = true
		}
	}

	elements := slackElements(blocks)
	byActionID := map[string]slackElement{}
	for _, e := range elements {
		if _, ok := byActionID[e.ActionID]; ok {
			return fmt.Errorf("action_id %q is used more than once", e.ActionID)
		}
		byActionID[e.ActionID] = e
		if !modal && slices.Contains(slackMessageElementTypes, e.Type) {
			return fmt.Errorf("an element of type %q cannot be in a message", e.Type)
		}
	}

	if err := checkSlackOverlays(s, blocks, input); err != nil {
		return err
	}

	if modal {
		return checkSlackRawOutput(s.Submit.Output, "submit", elements, input, output)
	}
	if len(s.Outputs) == 0 {
		return fmt.Errorf("a message form needs a minimum of one entry in %q: nothing can complete the task", "outputs")
	}
	for _, id := range sortedKeys(s.Outputs) {
		e, ok := byActionID[id]
		if !ok {
			return fmt.Errorf("outputs: %q is not an element", id)
		}
		if e.InInputBlock {
			return fmt.Errorf("outputs: %q is in an input block", id)
		}
		if err := checkSlackRawOutput(s.Outputs[id], strconv.Quote(id), elements, input, output); err != nil {
			return err
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

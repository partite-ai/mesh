package model

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// DefaultResourceTextCap is how many estimated tokens of text a resource in a
// turn's input may show inline. Over it, the resource shows its element alone,
// and the agent reads the text with read_resource.
const DefaultResourceTextCap = 8000

// Resources is what an encoder needs to show the resources a prompt refers to:
// each resource by its handle, and the bytes of the assets that hold content.
//
// It is given to an encoder as a part, and renders nothing itself.
//
// It belongs to one request to an agent, and reads assets under that
// request's context, since encoders are not given one.
type Resources struct {
	ctx       context.Context
	all       []*resource.Resource
	byHandle  map[string]*resource.Resource
	readAsset func(ctx context.Context, id string) (*resource.Content, error)
	textCap   int
}

// NewResources returns the resources of a conversation, with a reader for the
// assets that hold their content. A textCap of zero means
// DefaultResourceTextCap.
func NewResources(ctx context.Context, resources []*resource.Resource, readAsset func(ctx context.Context, id string) (*resource.Content, error), textCap int) *Resources {
	byHandle := make(map[string]*resource.Resource, len(resources))
	for _, r := range resources {
		byHandle[r.Handle] = r
	}
	if textCap <= 0 {
		textCap = DefaultResourceTextCap
	}
	return &Resources{ctx: ctx, all: resources, byHandle: byHandle, readAsset: readAsset, textCap: textCap}
}

// All returns the resources, in the order they entered the conversation.
func (r *Resources) All() []*resource.Resource {
	if r == nil {
		return nil
	}
	return r.all
}

// Resource returns the resource a handle names.
func (r *Resources) Resource(handle string) (*resource.Resource, bool) {
	if r == nil {
		return nil, false
	}
	found, ok := r.byHandle[handle]
	return found, ok
}

// ReadAsset reads the bytes an asset holds.
func (r *Resources) ReadAsset(id string) (*resource.Content, error) {
	if r == nil || r.readAsset == nil {
		return nil, fmt.Errorf("no asset %s", id)
	}
	return r.readAsset(r.ctx, id)
}

// NewResourcesPart returns the part that gives an encoder the resources.
func NewResourcesPart(resources *Resources) MessagePart {
	return resourcesPart{resources}
}

type resourcesPart struct {
	resources *Resources
}

func (p resourcesPart) EncodeMessagePart(encoder MessagePartEncoder) {
	encoder.EncodeResources(p.resources)
}

// A ShownResource is a resource as a prompt shows it where it is referred to:
// its element, and the content to show beside it, if any.
type ShownResource struct {
	Element string

	// Content is set when there is content to show. The encoder shows it as
	// its model's native block for its media type.
	Content *resource.Content
}

// What a model can be shown, as each encoder answers it: whether it takes
// content of a media type at all, and whether a given content fits its limits,
// such as an image size limit.
type ContentLimits struct {
	Takes func(mediaType string) bool
	Fits  func(content *resource.Content) bool
}

// ShowInInput returns how a resource referred to in a turn's input is shown.
// A resource whose bytes mesh holds is shown with its content, when the model
// takes its media type, the content fits the model's limits and, for text, the
// text cap. A resource from a server is shown by its element alone, since mesh
// reads nothing from a server at the start of a turn.
func (r *Resources) ShowInInput(held *resource.Resource, limits ContentLimits) (ShownResource, error) {
	assetID, holdsBytes := resource.AssetOf(&held.Descriptor)
	if !holdsBytes {
		return ShownResource{Element: ResourceElement(held, "")}, nil
	}
	if !limits.Takes(held.MimeType) {
		return ShownResource{Element: ResourceElement(held, "Its content cannot be shown here.")}, nil
	}
	content, err := r.ReadAsset(assetID)
	if err != nil {
		return ShownResource{}, err
	}
	if resource.IsText(held.MimeType) {
		if tokens := EstimateTokens(content.Text); tokens > r.textCap {
			return ShownResource{Element: ResourceElement(held, fmt.Sprintf(
				"It holds about %d tokens of text, more than is shown here. Read it with read_resource, in parts with offset and limit.", tokens))}, nil
		}
	} else if !limits.Fits(content) {
		return ShownResource{Element: ResourceElement(held, "Its content is too large to be shown here.")}, nil
	}
	return ShownResource{Element: ResourceElement(held, ""), Content: content}, nil
}

// EstimateTokens estimates the tokens of a text as a quarter of its
// characters. It is the same for every model, so a resource is treated the
// same whatever the model.
func EstimateTokens(text string) int {
	return (len([]rune(text)) + 3) / 4
}

// ResourceElement writes the element a resource is shown as: its handle, name,
// media type and description, and a note, if any. The URI is never shown: the
// agent refers to a resource by its handle.
func ResourceElement(r *resource.Resource, note string) string {
	var sb strings.Builder
	sb.WriteString("<resource handle=")
	sb.WriteString(strconv.Quote(r.Handle))
	if r.Name != "" {
		sb.WriteString(" name=")
		sb.WriteString(strconv.Quote(r.Name))
	}
	if r.MimeType != "" {
		sb.WriteString(" mime_type=")
		sb.WriteString(strconv.Quote(r.MimeType))
	}
	sb.WriteString(">")
	for _, line := range []string{r.Description, note} {
		if line != "" {
			sb.WriteString("\n")
			sb.WriteString(line)
		}
	}
	sb.WriteString("\n</resource>")
	return sb.String()
}

// UnknownResourceElement is what a reference to a resource the encoder was not
// given is shown as.
func UnknownResourceElement(handle string) string {
	return "<resource handle=" + strconv.Quote(handle) + ">\nThis resource is not available.\n</resource>"
}

// ResourceHandles returns the handles of the resources a value refers to, in
// the order they appear, each once.
func ResourceHandles(value serializable.Value) []string {
	collector := resourceHandleCollector{seen: map[string]bool{}}
	if value != nil {
		value.Encode(&collector)
	}
	return collector.handles
}

type resourceHandleCollector struct {
	seen    map[string]bool
	handles []string
}

func (c *resourceHandleCollector) String(string) {}
func (c *resourceHandleCollector) Bool(bool)     {}
func (c *resourceHandleCollector) Int(int)       {}
func (c *resourceHandleCollector) Float(float64) {}
func (c *resourceHandleCollector) List(v serializable.VList) {
	for _, item := range v.Items(nil) {
		if item != nil {
			item.Encode(c)
		}
	}
}
func (c *resourceHandleCollector) Map(v serializable.VMap) {
	for _, item := range v.Items() {
		if item != nil {
			item.Encode(c)
		}
	}
}
func (c *resourceHandleCollector) Reference(v serializable.VReference) {
	if v.Type() == resource.ReferenceType && !c.seen[v.ID()] {
		c.seen[v.ID()] = true
		c.handles = append(c.handles, v.ID())
	}
}

// ToolOutputItem is one value of a tool's output, as an encoder shows it.
type ToolOutputItem struct {
	// Text is set for an item shown as text: a string, a resource's element,
	// or any other value as JSON.
	Text string

	// AssetID is set for content held in an asset, which the encoder shows as
	// its model's native block.
	AssetID string
}

// ToolOutputItems returns how each value of a tool's output is shown. A
// resource is shown by its element; content that came with it follows as the
// next value.
func (r *Resources) ToolOutputItems(output []serializable.Value) ([]ToolOutputItem, error) {
	items := make([]ToolOutputItem, 0, len(output))
	for _, value := range output {
		if ref, ok := value.(serializable.VReference); ok {
			switch ref.Type() {
			case resource.ReferenceType:
				if held, ok := r.Resource(ref.ID()); ok {
					items = append(items, ToolOutputItem{Text: ResourceElement(held, "")})
				} else {
					items = append(items, ToolOutputItem{Text: UnknownResourceElement(ref.ID())})
				}
				continue
			case resource.AssetReferenceType:
				items = append(items, ToolOutputItem{AssetID: ref.ID()})
				continue
			}
		}
		if text, ok := value.(serializable.VString); ok {
			items = append(items, ToolOutputItem{Text: string(text)})
			continue
		}
		encoded, err := serializable.AppendJSON(nil, value)
		if err != nil {
			return nil, err
		}
		items = append(items, ToolOutputItem{Text: string(encoded)})
	}
	return items, nil
}

// CannotShowContent is the text shown in place of content a model cannot take
// in that place, such as an image in a tool result of a model whose tool
// results hold text only.
func CannotShowContent(mediaType string) string {
	return fmt.Sprintf("[content of type %s cannot be shown here]", mediaType)
}

// ToolOutputText returns a tool's output as text, for a model whose tool
// results hold text only. Text content held in an asset is shown inline; other
// content is noted with CannotShowContent.
func (r *Resources) ToolOutputText(output []serializable.Value) (string, error) {
	items, err := r.ToolOutputItems(output)
	if err != nil {
		return "", err
	}
	texts := make([]string, 0, len(items))
	for _, item := range items {
		if item.AssetID == "" {
			texts = append(texts, item.Text)
			continue
		}
		content, err := r.ReadAsset(item.AssetID)
		if err != nil {
			return "", err
		}
		if resource.IsText(content.MimeType) {
			texts = append(texts, content.Text)
		} else {
			texts = append(texts, CannotShowContent(content.MimeType))
		}
	}
	return strings.Join(texts, "\n"), nil
}

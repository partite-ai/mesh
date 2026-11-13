package model

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// DefaultResourceTextCap is how many estimated tokens of text a resource may
// render inline, unless it is shown in full. Over it, the resource renders its
// summary alone, and the agent reads the text with read_resource.
const DefaultResourceTextCap = 8000

// ErrResourceNotFound is returned for a reference to a handle the prompt has
// no resource for.
var ErrResourceNotFound = errors.New("resource not found")

// Where a resource is referred to.
type ResourceLocation int

const (
	ResourceLocationInput ResourceLocation = iota
	ResourceLocationToolResult
)

// How content is rendered where its resource is referred to.
type ResourceContentRenderMode int

const (
	ResourceContentRender              ResourceContentRenderMode = iota
	ResourceContentOmitUnsupportedType                           // the model doesn't take the media type
	ResourceContentOmitTooLarge                                  // over the model's size limit
	ResourceContentOmitOverTextCap                               // text over the cap, and not shown in full
)

// DecideResourceContentRenderMode decides how content with a summary is
// rendered, from whether the model takes its media type at the location and
// the most bytes it takes of it, zero for no limit. Text over the cap is
// omitted unless the resource is shown in full.
func DecideResourceContentRenderMode(summary resource.Summary, takes bool, maxBytes int64) ResourceContentRenderMode {
	if !takes {
		return ResourceContentOmitUnsupportedType
	}
	size := summary.Size.Value()
	if maxBytes > 0 && size > maxBytes {
		return ResourceContentOmitTooLarge
	}
	// A text holds about one token in four bytes.
	if resource.IsText(summary.MediaType) && !summary.ShowInFull && (size+3)/4 > DefaultResourceTextCap {
		return ResourceContentOmitOverTextCap
	}
	return ResourceContentRender
}

// RendersAllResourceContent renders all content where it is first referred
// to. A model with no limits of its own, such as a test model or one whose
// request fails before anything is rendered, embeds it.
type RendersAllResourceContent struct{}

func (RendersAllResourceContent) ResourceContentRenderMode(resource.Summary, ResourceLocation) ResourceContentRenderMode {
	return ResourceContentRender
}

// A ResourceRenderInstruction says what to render where a resource is
// referred to.
type ResourceRenderInstruction struct {
	HandleID string
	Summary  resource.Summary

	// Referable reports whether the model may know the handle. When it is
	// false, the content is rendered with no handle and no summary.
	Referable bool

	// Content is set when the content is rendered here.
	Content []byte

	// ContentMode is how the content is rendered when this is where it would
	// be. It is ResourceContentRender otherwise.
	ContentMode ResourceContentRenderMode
}

// Resources is what an encoder needs to render the resources a prompt refers
// to. A resource's content is rendered where it is first referred to, and
// every later reference renders its summary alone.
//
// It is given to an encoder as a part, and renders nothing itself.
type Resources struct {
	handles    []resource.Handle
	renderMode func(summary resource.Summary, location ResourceLocation) ResourceContentRenderMode

	// content is the content LoadContent read, by handle id, and deleted the
	// handles whose content was deleted.
	content map[string][]byte
	deleted map[string]bool

	// referred holds the handles referred to so far in one encoding.
	referred map[string]bool
}

// NewResources returns the resources of a conversation the model may see, for
// a model that decides with renderMode how content is rendered. Resources only
// for the user are left out.
func NewResources(handles []resource.Handle, renderMode func(summary resource.Summary, location ResourceLocation) ResourceContentRenderMode) *Resources {
	visible := make([]resource.Handle, 0, len(handles))
	for _, h := range handles {
		if !h.Resource().UserOnly() {
			visible = append(visible, h)
		}
	}
	return &Resources{
		handles:    visible,
		renderMode: renderMode,
		content:    map[string][]byte{},
		deleted:    map[string]bool{},
		referred:   map[string]bool{},
	}
}

// All returns the resources, in the order they entered the conversation.
func (r *Resources) All() []resource.Handle {
	if r == nil {
		return nil
	}
	return r.handles
}

// LoadContent reads the content the parts render: of each resource mesh has
// the content of, where it is first referred to, if the model can render it
// there. It runs before encoding, since encoding reads nothing.
func (r *Resources) LoadContent(ctx context.Context, parts []MessagePart) error {
	planner := &resourceContentPlanner{resources: r, referred: map[string]bool{}}
	for _, part := range parts {
		part.EncodeMessagePart(planner)
	}
	for _, h := range planner.toLoad {
		rc, err := h.Resource().(resource.Opener).Open(ctx)
		if errors.Is(err, resource.ErrContentNotFound) {
			r.deleted[h.ID()] = true
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to read the content of resource %s: %w", h.ID(), err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return fmt.Errorf("failed to read the content of resource %s: %w", h.ID(), err)
		}
		r.content[h.ID()] = data
	}
	return nil
}

// RenderInstruction returns what to render for a reference to a handle at a
// location. ErrResourceNotFound means no resource has the handle, and
// resource.ErrContentNotFound that its content was deleted; the instruction
// still holds the summary then.
func (r *Resources) RenderInstruction(handleID string, location ResourceLocation) (ResourceRenderInstruction, error) {
	h, ok := r.Handle(handleID)
	if !ok {
		return ResourceRenderInstruction{HandleID: handleID}, ErrResourceNotFound
	}
	instruction := ResourceRenderInstruction{
		HandleID:  handleID,
		Summary:   h.Resource().Summary(),
		Referable: h.Resource().ReferableByModel(),
	}
	if r.referred[handleID] {
		return instruction, nil
	}
	r.referred[handleID] = true
	if _, ok := h.Resource().(resource.Opener); !ok {
		return instruction, nil
	}
	if instruction.ContentMode = r.contentMode(instruction.Summary, location); instruction.ContentMode != ResourceContentRender {
		return instruction, nil
	}
	if r.deleted[handleID] {
		return instruction, resource.ErrContentNotFound
	}
	data, ok := r.content[handleID]
	if !ok {
		return instruction, fmt.Errorf("the content of resource %s was not loaded", handleID)
	}
	instruction.Content = data
	return instruction, nil
}

// Handle returns the handle with an id, if the model may see it.
func (r *Resources) Handle(handleID string) (resource.Handle, bool) {
	if r == nil {
		return nil, false
	}
	return resource.Find(r.handles, handleID)
}

func (r *Resources) contentMode(summary resource.Summary, location ResourceLocation) ResourceContentRenderMode {
	if r.renderMode == nil {
		return ResourceContentRender
	}
	return r.renderMode(summary, location)
}

// forEncoding returns the resources for one encoding, which starts with no
// handle referred to.
func (r *Resources) forEncoding() *Resources {
	if r == nil {
		return nil
	}
	copied := *r
	copied.referred = map[string]bool{}
	return &copied
}

// resourceContentPlanner walks the parts of a prompt the way an encoder does,
// and finds the content to load: each handle's first reference, where the
// model can render its content.
type resourceContentPlanner struct {
	NullMessagePartEncoder
	resources *Resources
	referred  map[string]bool
	toLoad    []resource.Handle
}

func (p *resourceContentPlanner) EncodeUserPromptPart(data serializable.Value) {
	for _, handle := range ResourceHandles(data) {
		p.refer(handle, ResourceLocationInput)
	}
}

func (p *resourceContentPlanner) EncodeToolOutput(_ string, output []serializable.Value, _ bool) {
	for _, value := range output {
		if ref, ok := value.(serializable.VReference); ok && ref.Type() == resource.ReferenceType {
			p.refer(ref.ID(), ResourceLocationToolResult)
		}
	}
}

func (p *resourceContentPlanner) refer(handleID string, location ResourceLocation) {
	if p.referred[handleID] {
		return
	}
	p.referred[handleID] = true
	h, ok := p.resources.Handle(handleID)
	if !ok {
		return
	}
	if _, ok := h.Resource().(resource.Opener); !ok {
		return
	}
	if p.resources.contentMode(h.Resource().Summary(), location) == ResourceContentRender {
		p.toLoad = append(p.toLoad, h)
	}
}

// NewResourcesPart returns the part that gives an encoder the resources.
func NewResourcesPart(resources *Resources) MessagePart {
	return resourcesPart{resources}
}

type resourcesPart struct {
	resources *Resources
}

func (p resourcesPart) EncodeMessagePart(encoder MessagePartEncoder) {
	encoder.EncodeResources(p.resources.forEncoding())
}

// ResourceElement returns the text most models read a reference to a
// resource as. With its content shown here, a text resource is its text in
// its element, and a media resource is a label for the block that follows.
// A resource the model may not refer to is its text alone, with no label
// before a block. Otherwise it is the element with the facts of its summary
// and why its content isn't shown. err is what RenderInstruction returned.
// The URI is never written: the agent refers to a resource by its handle.
func ResourceElement(instruction ResourceRenderInstruction, err error) string {
	if err != nil || instruction.Content == nil {
		return resourceSummaryElement(instruction, err)
	}
	text := resource.IsText(instruction.Summary.MediaType)
	switch {
	case !instruction.Referable && text:
		return string(instruction.Content)
	case !instruction.Referable:
		return ""
	}
	open := "<resource handle=" + strconv.Quote(instruction.HandleID)
	if name := instruction.Summary.Name; name != "" {
		open += " name=" + strconv.Quote(name)
	}
	if !text {
		return open + "/>"
	}
	return open + ">\n" + string(instruction.Content) + "\n</resource>"
}

// resourceSummaryElement is the element of a resource whose content isn't
// shown here: its handle, the facts of its summary, and why.
func resourceSummaryElement(instruction ResourceRenderInstruction, err error) string {
	if errors.Is(err, ErrResourceNotFound) || (err != nil && !errors.Is(err, resource.ErrContentNotFound)) {
		return "<resource handle=" + strconv.Quote(instruction.HandleID) + ">\nThis resource is not available.\n</resource>"
	}
	s := instruction.Summary
	var sb strings.Builder
	sb.WriteString("<resource handle=")
	sb.WriteString(strconv.Quote(instruction.HandleID))
	attribute := func(name, value string) {
		if value != "" {
			sb.WriteString(" ")
			sb.WriteString(name)
			sb.WriteString("=")
			sb.WriteString(strconv.Quote(value))
		}
	}
	attribute("kind", string(s.Kind))
	attribute("name", s.Name)
	attribute("mime_type", s.MediaType)
	if s.AsOf.HasValue() {
		attribute("as_of", s.AsOf.Value().UTC().Format(time.RFC3339))
	}
	if s.Kind == resource.KindReadResult {
		attribute("of", s.Of)
		attribute("read_at", s.ReadAt.UTC().Format(time.RFC3339))
		if s.Offset.HasValue() {
			attribute("offset", strconv.Itoa(s.Offset.Value()))
		}
		if s.Limit.HasValue() {
			attribute("limit", strconv.Itoa(s.Limit.Value()))
		}
	}
	sb.WriteString(">")

	// The note says why the content isn't shown here, or how to read it.
	var note string
	switch {
	case errors.Is(err, resource.ErrContentNotFound):
		note = "Its content is no longer available."
	case instruction.ContentMode == ResourceContentOmitUnsupportedType:
		note = "Its content cannot be shown here."
	case instruction.ContentMode == ResourceContentOmitTooLarge && s.Kind == resource.KindReadResult:
		note = fmt.Sprintf("What was read is too large to be shown here. Read a smaller part of %s.", s.Of)
	case instruction.ContentMode == ResourceContentOmitTooLarge:
		note = "Its content is too large to be shown here."
	case instruction.ContentMode == ResourceContentOmitOverTextCap:
		note = fmt.Sprintf("It holds about %d tokens of text, more than is shown here. Read it with read_resource, in parts with offset and limit.", (s.Size.Value()+3)/4)
	case s.Kind == resource.KindLink:
		note = "Read it with read_resource."
	}
	for _, line := range []string{s.Description, note} {
		if line != "" {
			sb.WriteString("\n")
			sb.WriteString(line)
		}
	}
	sb.WriteString("\n</resource>")
	return sb.String()
}

// CannotShowContent is the text rendered in place of content an encoder has
// no block for.
func CannotShowContent(mediaType string) string {
	return fmt.Sprintf("[content of type %s cannot be shown here]", mediaType)
}

// ToolOutputValueText returns a value of a tool's output, other than a
// resource reference, as text: a string as it is, anything else as JSON.
func ToolOutputValueText(value serializable.Value) (string, error) {
	if text, ok := value.(serializable.VString); ok {
		return string(text), nil
	}
	encoded, err := serializable.AppendRawJSON(nil, value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// ToolOutputResourceText returns the text a resource in a tool's output reads
// as: its element, as ResourceElement returns it, except that the text of a
// resource the model may not refer to, a read result, is in the call's tag,
// since it is cited as the call. err is what RenderInstruction returned.
func ToolOutputResourceText(callID string, instruction ResourceRenderInstruction, err error) string {
	text := ResourceElement(instruction, err)
	if err == nil && !instruction.Referable && instruction.Content != nil && text != "" {
		return fmt.Sprintf("<tool_call_results tool_call_id=%q>%s</tool_call_results>", callID, text)
	}
	return text
}

// ToolOutputText returns a tool's output as text, for a model whose tool
// results hold text only: each value in a tag that names its call, which is
// how the model cites the call, and each resource as ToolOutputResourceText
// returns it. One call's id may thus appear in several tags. Such a model renders no media in a tool
// result.
func ToolOutputText(callID string, resources *Resources, output []serializable.Value) (string, error) {
	texts := make([]string, 0, len(output))
	for _, value := range output {
		if ref, ok := value.(serializable.VReference); ok && ref.Type() == resource.ReferenceType {
			instruction, err := resources.RenderInstruction(ref.ID(), ResourceLocationToolResult)
			if text := ToolOutputResourceText(callID, instruction, err); text != "" {
				texts = append(texts, text)
			}
			continue
		}
		text, err := ToolOutputValueText(value)
		if err != nil {
			return "", err
		}
		texts = append(texts, fmt.Sprintf("<tool_call_results tool_call_id=%q>%s</tool_call_results>", callID, text))
	}
	return strings.Join(texts, "\n"), nil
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

// PartsResourceHandles returns the handles of the resources the inputs and
// tool outputs of parts refer to, in the order they appear, each once. They
// are the only parts that refer to resources.
func PartsResourceHandles(parts []MessagePart) []string {
	collector := partsResourceHandleCollector{resourceHandleCollector: resourceHandleCollector{seen: map[string]bool{}}}
	for _, part := range parts {
		part.EncodeMessagePart(&collector)
	}
	return collector.handles
}

type partsResourceHandleCollector struct {
	NullMessagePartEncoder
	resourceHandleCollector
}

func (c *partsResourceHandleCollector) EncodeUserPromptPart(data serializable.Value) {
	if data != nil {
		data.Encode(&c.resourceHandleCollector)
	}
}

func (c *partsResourceHandleCollector) EncodeToolOutput(_ string, output []serializable.Value, _ bool) {
	for _, value := range output {
		if value != nil {
			value.Encode(&c.resourceHandleCollector)
		}
	}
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

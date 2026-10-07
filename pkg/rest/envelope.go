package rest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

func parseConversationRequest[T any, PT interface {
	*T
	conversationRequestType
}](r *http.Request, requireBody bool) (*T, *optionSet, response) {
	headerConvOpts, response := optionSetFromHeaders(r)
	if response != nil {
		return nil, headerConvOpts, response
	}

	// An optional body may be empty, so peek to see if there is one. A
	// required body needs no peek: decoding an empty one fails.
	if !requireBody {
		// The peek reads into br, so every later read of the body goes
		// through br. Otherwise ParseMultipartForm would miss the peeked bytes.
		br := bufio.NewReader(r.Body)
		r.Body = struct {
			io.Reader
			io.Closer
		}{br, r.Body}

		if _, err := br.Peek(1); err != nil {
			if errors.Is(err, io.EOF) {
				// No body content, just return the values from the headers
				return nil, headerConvOpts, nil
			}

			log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing request body", slog.Any("error", err))
			return nil, nil, &errorResponse{
				err: errors.Enhanced(err).WithCategory(errors.ErrorCategoryValidation).WithUserMessage("error parsing request body"),
			}
		}
	}

	ct := r.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/json"
	}

	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing content type", slog.Any("error", err))
		return nil, nil, unsupportedMediaTypeResponse{}
	}

	var target T
	switch mediaType {
	case "application/json":
		if err := json.NewDecoder(r.Body).Decode(&target); err != nil {
			return nil, nil, &errorResponse{
				err: errors.Enhanced(err).WithCategory(errors.ErrorCategoryValidation).WithUserMessage("unreadable request body"),
			}
		}
	case "multipart/form-data":
		err = r.ParseMultipartForm(1024 * 1024)
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing multipart form", slog.Any("error", err))
			return nil, nil, &errorResponse{
				err: errors.Enhanced(err).WithCategory(errors.ErrorCategoryValidation).WithUserMessage("error parsing multipart form"),
			}
		}
		if response := ((PT)(&target)).decodeMultipart(r, r.MultipartForm); response != nil {
			return nil, nil, response
		}
	default:
		return nil, nil, &unsupportedMediaTypeResponse{}
	}

	mergedOpts, response := headerConvOpts.merge(r, ((PT)(&target)).getOptionSet())
	if response != nil {
		return nil, nil, response
	}

	return &target, mergedOpts, nil
}

type conversationRequestType interface {
	getOptionSet() *optionSet
	decodeMultipart(r *http.Request, form *multipart.Form) response
}

type newEmptyConversationRequest struct {
	ConversationTags    []*common.Tag             `json:"tags"`
	ExternalID          optional.Optional[string] `json:"external_id"`
	NotificationChannel optional.Optional[string] `json:"notification_channel"`
	Tracing             optional.Optional[bool]   `json:"tracing_enabled"`
}

func (e *newEmptyConversationRequest) getOptionSet() *optionSet {
	return &optionSet{
		ConversationTags:    e.ConversationTags,
		ExternalID:          e.ExternalID,
		NotificationChannel: e.NotificationChannel,
		Tracing:             e.Tracing,
	}
}

func (e *newEmptyConversationRequest) decodeMultipart(r *http.Request, form *multipart.Form) response {
	return &unsupportedMediaTypeResponse{}
}

type requestOptions struct {
	Tags []*common.Tag `json:"tags"`
}

func (e *requestOptions) getOptionSet() *optionSet {
	var os optionSet
	for _, t := range e.Tags {
		os.RequestTags = append(os.RequestTags, &conversation.Tag{
			Name:  t.Name,
			Value: t.Value,
		})
	}
	return &os
}

type newConversationWithInitialRequest struct {
	Body        serializable.Value
	Attachments []*multipart.FileHeader
	options     *optionSet
}

func (e *newConversationWithInitialRequest) decodeMultipart(r *http.Request, form *multipart.Form) response {
	requests := form.Value["input_message"]
	switch len(requests) {
	case 1:
		v, err := serializable.ReadJSON(strings.NewReader(requests[0]))
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error parsing input_message", log.Any("err", err))
			return &parameterErrorResponse{
				parameter: "requestBody",
				message:   "invalid input_message, expected JSON data",
			}
		}
		e.Body = v
	default:
		log.LogAttrs(r.Context(), slog.LevelInfo, "exactly one input_message part expected")
		return &parameterErrorResponse{
			parameter: "requestBody",
			message:   "exactly one input_message part expected",
		}
	}

	e.Attachments = form.File["attachments"]

	var opts *optionSet
	conversationOptsField := form.Value["conversation_options"]
	switch len(conversationOptsField) {
	case 0:
		// nothing to do
	case 1:
		var convReq newEmptyConversationRequest
		if err := json.Unmarshal([]byte(conversationOptsField[0]), &convReq); err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error parsing conversation_options", log.Any("err", err))
			return &parameterErrorResponse{
				parameter: "requestBody",
				message:   "conversation_options malformed, expected JSON",
			}
		}
		var errResp response
		opts, errResp = opts.merge(r, convReq.getOptionSet())
		if errResp != nil {
			return errResp
		}
	default:
		log.LogAttrs(r.Context(), slog.LevelInfo, "zero or one conversation_options part expected")
		return &parameterErrorResponse{
			parameter: "requestBody",
			message:   "zero or one conversation_options part expected",
		}
	}

	requestOptsField := form.Value["request_options"]
	switch len(requestOptsField) {
	case 0:
		// nothing to do
	case 1:
		var reqOpts requestOptions
		if err := json.Unmarshal([]byte(requestOptsField[0]), &reqOpts); err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error parsing request_options", log.Any("err", err))
			return &parameterErrorResponse{
				parameter: "requestBody",
				message:   "request_options malformed, expected JSON",
			}
		}
		var errResp response
		opts, errResp = opts.merge(r, reqOpts.getOptionSet())
		if errResp != nil {
			return errResp
		}
	default:
		log.LogAttrs(r.Context(), slog.LevelInfo, "zero or one request_options part expected")
		return &parameterErrorResponse{
			parameter: "requestBody",
			message:   "zero or one request_options part expected",
		}
	}

	e.options = opts

	return nil
}

func (r *newConversationWithInitialRequest) getOptionSet() *optionSet {
	return r.options
}

func (r *newConversationWithInitialRequest) UnmarshalJSON(data []byte) error {
	v, err := serializable.ReadJSON(bytes.NewReader(data))
	if err != nil {
		return err
	}
	r.Body = v
	return nil
}

type newRequestForExistingConversation struct {
	Body        serializable.Value
	Attachments []*multipart.FileHeader
	options     *optionSet
}

func (e *newRequestForExistingConversation) decodeMultipart(r *http.Request, form *multipart.Form) response {
	requests := form.Value["input_message"]
	switch len(requests) {
	case 1:
		v, err := serializable.ReadJSON(strings.NewReader(requests[0]))
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error parsing input_message", log.Any("err", err))
			return &parameterErrorResponse{
				parameter: "requestBody",
				message:   "invalid input_message, expected JSON data",
			}
		}
		e.Body = v
	default:
		log.LogAttrs(r.Context(), slog.LevelInfo, "exactly one input_message part expected")
		return &parameterErrorResponse{
			parameter: "requestBody",
			message:   "exactly one input_message part expected",
		}
	}

	e.Attachments = form.File["attachments"]

	var opts *optionSet
	requestOptsField := form.Value["request_options"]
	switch len(requestOptsField) {
	case 0:
		// nothing to do
	case 1:
		var reqOpts requestOptions
		if err := json.Unmarshal([]byte(requestOptsField[0]), &reqOpts); err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error parsing request_options", log.Any("err", err))
			return &parameterErrorResponse{
				parameter: "requestBody",
				message:   "request_options malformed, expected JSON",
			}
		}
		var errResp response
		opts, errResp = opts.merge(r, reqOpts.getOptionSet())
		if errResp != nil {
			return errResp
		}
	default:
		log.LogAttrs(r.Context(), slog.LevelInfo, "zero or one request_options part expected")
		return &parameterErrorResponse{
			parameter: "requestBody",
			message:   "zero or one request_options part expected",
		}
	}

	e.options = opts

	return nil
}

func (r *newRequestForExistingConversation) getOptionSet() *optionSet {
	return r.options
}

func (r *newRequestForExistingConversation) UnmarshalJSON(data []byte) error {
	v, err := serializable.ReadJSON(bytes.NewReader(data))
	if err != nil {
		return err
	}
	r.Body = v
	return nil
}

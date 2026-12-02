package rest

import (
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
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// maxMultipartMemory is how much of a multipart body is held in memory; the
// rest is written to temporary files.
const maxMultipartMemory = 1024 * 1024

// maxJSONBodyBytes bounds a JSON request body. It matches the MCP SDK's
// default limit.
const maxJSONBodyBytes = 4 << 20

// maxMultipartBodyBytes bounds a multipart request body, its files included,
// which also bounds the temporary files it spills to.
const maxMultipartBodyBytes = 32 << 20

// bodyReadProblem is the response to a body that could not be read: too large
// when it is over limit, or else a problem with the body saying message.
func bodyReadProblem(err error, limit int64, message string) response {
	if _, ok := errors.AsT[*http.MaxBytesError](err); ok {
		return tooLargeResponse{limit}
	}
	return parameterErrorResponse{"requestBody", message}
}

// bufferRequestBody reads a request's body before next runs. A handler that
// opens a transaction then does not hold it while a slow client sends the
// body.
//
// A multipart body is parsed into r.MultipartForm, which keeps files over
// maxMultipartMemory in temporary files. They are removed once next returns:
// the server removes only the files of a form parsed onto the request it gave
// the handler, and handlers parse onto copies made with WithContext. Any other
// body is read into memory, up to maxJSONBodyBytes.
func bufferRequestBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mediaType == "multipart/form-data" {
			r.Body = http.MaxBytesReader(w, r.Body, maxMultipartBodyBytes)
			if err := r.ParseMultipartForm(maxMultipartMemory); err != nil {
				log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing multipart form", slog.Any("error", err))
				bodyReadProblem(err, maxMultipartBodyBytes, "the multipart body could not be read").WriteResponse(w)
				return
			}
			defer func() {
				if err := r.MultipartForm.RemoveAll(); err != nil {
					log.LogAttrs(r.Context(), slog.LevelWarn, "error removing uploaded files", slog.Any("error", err))
				}
			}()
			// The parser stops at the closing boundary. Whatever follows it is
			// read now too, so nothing of the body is left for the handler's
			// transaction to wait on.
			if _, err := io.Copy(io.Discard, r.Body); err != nil {
				bodyReadProblem(err, maxMultipartBodyBytes, "the multipart body could not be read").WriteResponse(w)
				return
			}
		} else {
			data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBodyBytes))
			if err != nil {
				bodyReadProblem(err, maxJSONBodyBytes, "the body could not be read").WriteResponse(w)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(data))
		}
		next.ServeHTTP(w, r)
	})
}

// createConversationBody is the body of POST /conversations.
type createConversationBody struct {
	Mesh    *conversationMesh         `json:"mesh"`
	RouteID optional.Optional[string] `json:"route_id"`
	newConversationSettings
	Intent optional.Optional[string] `json:"intent"`
	Input  json.RawMessage           `json:"input"`
}

// conversationMesh is the mesh a conversation runs on, and which of its
// versions.
type conversationMesh struct {
	ID           optional.Optional[string] `json:"id"`
	Version      optional.Optional[int]    `json:"version"`
	VersionLabel optional.Optional[string] `json:"version_label"`
	Latest       optional.Optional[bool]   `json:"latest"`
}

// target returns the mesh version or route the conversation runs on. A mesh
// names exactly one of version, version_label and latest, so the latest
// version is never used by accident; a route picks its own version.
func (b *createConversationBody) target() (optional.Optional[mesh.ID], optional.Optional[int], optional.Optional[string], optional.Optional[mesh.RouteID], response) {
	var meshID optional.Optional[mesh.ID]
	var ordinal optional.Optional[int]
	var label optional.Optional[string]
	var routeID optional.Optional[mesh.RouteID]

	if (b.Mesh != nil) == b.RouteID.HasValue() {
		return meshID, ordinal, label, routeID, parameterErrorResponse{"mesh", "name exactly one of mesh and route_id"}
	}
	if b.RouteID.HasValue() {
		return meshID, ordinal, label, optional.Of(mesh.RouteID(b.RouteID.Value())), nil
	}

	m := b.Mesh
	if !m.ID.HasValue() {
		return meshID, ordinal, label, routeID, parameterErrorResponse{"mesh.id", "mesh.id is required"}
	}
	versionsNamed := 0
	for _, named := range []bool{m.Version.IsSet(), m.VersionLabel.IsSet(), m.Latest.IsSet()} {
		if named {
			versionsNamed++
		}
	}
	if versionsNamed != 1 {
		return meshID, ordinal, label, routeID, parameterErrorResponse{"mesh", "name exactly one of mesh.version, mesh.version_label and mesh.latest"}
	}
	meshID = optional.Of(mesh.ID(m.ID.Value()))
	switch {
	case m.Version.HasValue():
		ordinal = optional.Of(m.Version.Value())
	case m.VersionLabel.HasValue():
		label = optional.Of(m.VersionLabel.Value())
	case !m.Latest.HasValue() || !m.Latest.Value():
		return meshID, ordinal, label, routeID, parameterErrorResponse{"mesh.latest", "mesh.latest must be true when given"}
	}
	return meshID, ordinal, label, routeID, nil
}

func (b *createConversationBody) input() (serializable.VMap, response) {
	return parseInput(b.Input)
}

// createRequestBody is the body of POST /conversations/{conversation_id}/requests.
type createRequestBody struct {
	Intent optional.Optional[string] `json:"intent"`
	Input  json.RawMessage           `json:"input"`
	Tags   []*common.Tag             `json:"tags"`
}

// parseInput reads an input, which is an object. An absent or null input is
// nil.
func parseInput(raw json.RawMessage) (serializable.VMap, response) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	value, err := serializable.ReadRawJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, parameterErrorResponse{"input", "input is not valid JSON"}
	}
	input, ok := value.(serializable.VMap)
	if !ok {
		return nil, parameterErrorResponse{"input", "input must be an object"}
	}
	return input, nil
}

// readBody decodes a JSON body into into, or a multipart body whose params
// part holds that JSON and whose attachments parts are files. Unknown fields
// are refused, so a misspelled option is not silently ignored.
func readBody(r *http.Request, into any, required bool) ([]*multipart.FileHeader, response) {
	contentType := r.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/json"
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, unsupportedMediaTypeResponse{}
	}

	switch mediaType {
	case "application/json":
		data, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxJSONBodyBytes))
		if err != nil {
			return nil, bodyReadProblem(err, maxJSONBodyBytes, "the body could not be read")
		}
		if len(bytes.TrimSpace(data)) == 0 {
			if required {
				return nil, parameterErrorResponse{"requestBody", "a body is required"}
			}
			return nil, nil
		}
		return nil, decodeStrict(r, data, into)
	case "multipart/form-data":
		r.Body = http.MaxBytesReader(nil, r.Body, maxMultipartBodyBytes)
		if err := r.ParseMultipartForm(maxMultipartMemory); err != nil {
			log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing multipart form", slog.Any("error", err))
			return nil, bodyReadProblem(err, maxMultipartBodyBytes, "the multipart body could not be read")
		}
		params, resp := multipartParamsPart(r.MultipartForm)
		if resp != nil {
			return nil, resp
		}
		if resp := decodeStrict(r, params, into); resp != nil {
			return nil, resp
		}
		return r.MultipartForm.File["attachments"], nil
	default:
		return nil, unsupportedMediaTypeResponse{}
	}
}

func decodeStrict(r *http.Request, data []byte, into any) response {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "error decoding body", slog.Any("error", err))
		message := err.Error()
		if field, ok := strings.CutPrefix(message, "json: unknown field "); ok {
			return parameterErrorResponse{strings.Trim(field, `"`), "unknown field " + field}
		}
		return parameterErrorResponse{"requestBody", "the body is not valid JSON for this operation: " + message}
	}
	return nil
}

// multipartParamsPart returns the JSON of a multipart body's params part.
// A browser that sends the part as a JSON Blob gives it a file name, which
// makes it a file to the form parser, so the part is read either way.
func multipartParamsPart(form *multipart.Form) ([]byte, response) {
	values, files := form.Value["params"], form.File["params"]
	if len(values)+len(files) != 1 {
		return nil, parameterErrorResponse{"params", "a multipart body needs exactly one params part"}
	}
	if len(values) == 1 {
		return []byte(values[0]), nil
	}
	f, err := files[0].Open()
	if err != nil {
		return nil, parameterErrorResponse{"params", "the params part could not be read"}
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, parameterErrorResponse{"params", "the params part could not be read"}
	}
	return data, nil
}

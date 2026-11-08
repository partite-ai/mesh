package oauth

import (
	"errors"
	"fmt"

	"golang.org/x/oauth2"
)

// WithoutResponseBody returns err without the body of a token endpoint's
// response. oauth2 puts the whole body in the error when the response isn't
// an OAuth error, and whoever configures a flow names the endpoint, so the
// body could be any page, such as one from an internal service. An OAuth
// error keeps its code and description.
func WithoutResponseBody(err error) error {
	var retrieveErr *oauth2.RetrieveError
	if !errors.As(err, &retrieveErr) || retrieveErr.ErrorCode != "" || retrieveErr.Response == nil {
		return err
	}
	return fmt.Errorf("token endpoint returned %s", retrieveErr.Response.Status)
}

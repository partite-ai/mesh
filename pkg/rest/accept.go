package rest

import (
	"mime"
	"net/http"
	"strconv"
	"strings"
)

// negotiateMediaType picks the media type from offers that the Accept header
// of r prefers. offers[0] is the default: it is picked when Accept is absent,
// and wins ties. It returns false when Accept allows none of offers.
//
// An offer gets the q of the most specific range that matches it. Offers are
// ranked by that q, then by how specific the range is, so "application/json,
// */*" picks application/json over the default.
func negotiateMediaType(r *http.Request, offers []string) (string, bool) {
	accept := strings.Join(r.Header.Values("Accept"), ",")
	if strings.TrimSpace(accept) == "" {
		return offers[0], true
	}
	ranges := parseAcceptRanges(accept)

	picked := ""
	pickedQ := 0.0
	pickedSpecificity := -1
	for _, offer := range offers {
		q, specificity := matchAcceptRanges(ranges, offer)
		if q <= 0 {
			continue
		}
		if q > pickedQ || (q == pickedQ && specificity > pickedSpecificity) {
			picked, pickedQ, pickedSpecificity = offer, q, specificity
		}
	}
	return picked, picked != ""
}

type acceptRange struct {
	mediaType string
	q         float64
}

// parseAcceptRanges reads the ranges of an Accept header. It skips ranges
// that do not parse.
func parseAcceptRanges(accept string) []acceptRange {
	var ranges []acceptRange
	for part := range strings.SplitSeq(accept, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		mediaType, params, err := mime.ParseMediaType(part)
		if err != nil || !strings.Contains(mediaType, "/") {
			continue
		}
		q := 1.0
		if raw, ok := params["q"]; ok {
			parsed, err := strconv.ParseFloat(raw, 64)
			if err != nil || parsed < 0 || parsed > 1 {
				continue
			}
			q = parsed
		}
		ranges = append(ranges, acceptRange{mediaType: mediaType, q: q})
	}
	return ranges
}

// matchAcceptRanges returns the q of the most specific range that matches
// offer, and that range's specificity: 2 for an exact type, 1 for type/*, 0
// for */*. It returns a q of 0 when no range matches.
func matchAcceptRanges(ranges []acceptRange, offer string) (float64, int) {
	offerType, _, _ := strings.Cut(offer, "/")
	q := 0.0
	specificity := -1
	for _, ar := range ranges {
		var s int
		switch {
		case ar.mediaType == offer:
			s = 2
		case ar.mediaType == offerType+"/*":
			s = 1
		case ar.mediaType == "*/*":
			s = 0
		default:
			continue
		}
		if s > specificity {
			q, specificity = ar.q, s
		}
	}
	return q, specificity
}

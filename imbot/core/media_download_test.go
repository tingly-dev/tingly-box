package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// A body over MaxInboundMedia fails without being read whole, whether its
// size is announced or only found while reading.
func TestFetchBoundedRefusesOversizedBodies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/announced":
			w.Header().Set("Content-Length", strconv.FormatInt(MaxInboundMedia+1, 10))
		case "/streamed":
			w.Header().Set("Transfer-Encoding", "chunked")
			chunk := make([]byte, 1<<20)
			for i := int64(0); i <= MaxInboundMedia>>20; i++ {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		default:
			_, _ = w.Write([]byte("ok"))
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	got, err := FetchBounded(ctx, nil, srv.URL+"/small", nil)
	require.NoError(t, err)
	require.Equal(t, "ok", string(got))
	_, err = FetchBounded(ctx, nil, srv.URL+"/announced", nil)
	require.ErrorIs(t, err, ErrMediaTooLarge)
	_, err = FetchBounded(ctx, nil, srv.URL+"/streamed", nil)
	require.ErrorIs(t, err, ErrMediaTooLarge)
}

package rollapp

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func appendProtoVarint(b []byte, v uint64) []byte {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], v)
	return append(b, tmp[:n]...)
}

func buildRollappParamsResponse(t *testing.T, drsVersion uint64, includeParams bool) []byte {
	t.Helper()

	params := []byte{0x0a, 8} // field 1 (da), wire type 2, length 8
	params = append(params, []byte("celestia")...)
	if drsVersion != 0 {
		params = append(params, 0x10) // field 2 (drs_version), wire type 0
		params = appendProtoVarint(params, drsVersion)
	}

	resp := []byte{}
	if includeParams {
		resp = append(resp, 0x0a) // field 1 (params), wire type 2
		resp = appendProtoVarint(resp, uint64(len(params)))
		resp = append(resp, params...)
	}
	return resp
}

func TestDecodeDrsVersion(t *testing.T) {
	tests := []struct {
		name    string
		value   []byte
		want    int
		wantErr bool
	}{
		{
			name:  "valid drs version",
			value: buildRollappParamsResponse(t, 9, true),
			want:  9,
		},
		{
			name:  "zero value omitted in proto3",
			value: buildRollappParamsResponse(t, 0, true),
			want:  0,
		},
		{
			name:    "missing params",
			value:   buildRollappParamsResponse(t, 0, false),
			wantErr: true,
		},
		{
			name:    "empty response",
			value:   []byte{},
			wantErr: true,
		},
		{
			name:    "invalid protobuf",
			value:   []byte{0x0a, 0xff},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeDrsVersion(tt.value)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got drs version %d", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got drs version %d, want %d", got, tt.want)
			}
		})
	}
}

func TestGetDrsVersionFromNode(t *testing.T) {
	const wantDrsVersion = 12

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Path string `json:"path"`
				Data string `json:"data"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Method != "abci_query" {
			t.Errorf("got method %q, want abci_query", req.Method)
		}
		if req.Params.Path != rollappParamsQueryPath {
			t.Errorf("got path %q, want %q", req.Params.Path, rollappParamsQueryPath)
		}
		if req.Params.Data != "" {
			t.Errorf("got data %q, want empty", req.Params.Data)
		}

		value := base64.StdEncoding.EncodeToString(
			buildRollappParamsResponse(t, wantDrsVersion, true),
		)
		_, _ = fmt.Fprintf(
			w,
			`{"jsonrpc":"2.0","id":%s,"result":{"response":{"code":0,"log":"","value":"%s"}}}`,
			req.ID,
			value,
		)
	}))
	defer server.Close()

	got, err := getDrsVersionFromNode(server.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != wantDrsVersion {
		t.Fatalf("got drs version %d, want %d", got, wantDrsVersion)
	}
}

func TestGetDrsVersionFromNodeQueryError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID json.RawMessage `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		_, _ = fmt.Fprintf(
			w,
			`{"jsonrpc":"2.0","id":%s,"result":{"response":{"code":7,"log":"boom"}}}`,
			req.ID,
		)
	}))
	defer server.Close()

	if _, err := getDrsVersionFromNode(server.URL); err == nil {
		t.Fatal("expected error for non-zero ABCI response code")
	}
}

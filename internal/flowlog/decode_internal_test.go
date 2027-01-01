package flowlog

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestConnectionCountsDecode pins what decoding a connection means on both
// shapes the ingestion paths use: a single record (stream, replay, object
// store) through json.Unmarshal, and a polled response through json.Decoder.
func TestConnectionCountsDecode(t *testing.T) {
	src := func(present bool, proto int) ConnectionCounts {
		return ConnectionCounts{Proto: proto, Src: "a", protoPresent: present}
	}
	for _, tc := range []struct {
		name    string
		conn    string
		want    ConnectionCounts
		fails   bool
		wantErr string // struct field named by the UnmarshalTypeError
	}{
		{name: "omitted", conn: `{"src":"a"}`, want: src(false, 0)},
		{name: "null", conn: `{"proto":null,"src":"a"}`, want: src(false, 0)},
		{name: "zero", conn: `{"proto":0,"src":"a"}`, want: src(true, 0)},
		{name: "non-zero", conn: `{"proto":17,"src":"a"}`, want: src(true, 17)},
		{name: "case-insensitive key", conn: `{"PROTO":6,"src":"a"}`, want: src(true, 6)},
		{name: "duplicate last wins", conn: `{"proto":6,"proto":17,"src":"a"}`, want: src(true, 17)},
		{name: "duplicate then null", conn: `{"proto":6,"proto":null,"src":"a"}`, want: src(false, 0)},
		{name: "unknown field", conn: `{"src":"a","extra":{"proto":9}}`, want: src(false, 0)},
		{name: "null element", conn: `null`, want: ConnectionCounts{}},
		{name: "counters", conn: `{"dst":"b","txPkts":1,"txBytes":2,"rxPkts":3,"rxBytes":4}`,
			want: ConnectionCounts{Dst: "b", TxPkts: 1, TxBytes: 2, RxPkts: 3, RxBytes: 4}},
		{name: "string proto", conn: `{"proto":"6"}`, fails: true, wantErr: "proto"},
		{name: "float proto", conn: `{"proto":6.5}`, fails: true, wantErr: "proto"},
		{name: "exponent proto", conn: `{"proto":6e0}`, fails: true, wantErr: "proto"},
		{name: "overflow proto", conn: `{"proto":99999999999999999999}`, fails: true, wantErr: "proto"},
		{name: "bool proto", conn: `{"proto":true}`, fails: true, wantErr: "proto"},
		{name: "string counter", conn: `{"txBytes":"1"}`, fails: true, wantErr: "txBytes"},
		{name: "array element", conn: `[]`, fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := `{"virtualTraffic":[` + tc.conn + `]}`
			var flow FlowLog
			var resp NetworkResponse
			for path, decode := range map[string]func() ([]ConnectionCounts, error){
				"record": func() ([]ConnectionCounts, error) {
					err := json.Unmarshal([]byte(record), &flow)
					return flow.VirtualTraffic, err
				},
				"response": func() ([]ConnectionCounts, error) {
					err := json.NewDecoder(strings.NewReader(`{"logs":[` + record + `]}`)).Decode(&resp)
					if len(resp.Logs) != 1 {
						return nil, err
					}
					return resp.Logs[0].VirtualTraffic, err
				},
			} {
				got, err := decode()
				if tc.fails {
					var typeErr *json.UnmarshalTypeError
					if !errors.As(err, &typeErr) {
						t.Fatalf("%s: error = %v, want *json.UnmarshalTypeError", path, err)
					}
					if !strings.HasSuffix(typeErr.Field, tc.wantErr) {
						t.Errorf("%s: error field = %q, want suffix %q", path, typeErr.Field, tc.wantErr)
					}
					continue
				}
				if err != nil {
					t.Fatalf("%s: %v", path, err)
				}
				if len(got) != 1 || got[0] != tc.want {
					t.Errorf("%s: got %+v, want %+v", path, got, tc.want)
				}
			}
		})
	}
}

// TestConnectionCountsDecodeReplacesReusedValue keeps a decode into a
// populated connection from leaking the previous presence or counters.
func TestConnectionCountsDecodeReplacesReusedValue(t *testing.T) {
	for _, body := range []string{`{"dst":"b"}`, `null`} {
		got := ConnectionCounts{Proto: 6, Src: "a", TxBytes: 9, protoPresent: true}
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if got.protocolPresent() || got.Src != "" || got.TxBytes != 0 {
			t.Errorf("%s: reused value kept %+v", body, got)
		}
	}
}

func TestConnectionCountsMarshal(t *testing.T) {
	got, err := json.Marshal(ConnectionCounts{Src: "a", protoPresent: true})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"proto":0,"src":"a","dst":"","txPkts":0,"txBytes":0,"rxPkts":0,"rxBytes":0}`
	if string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// BenchmarkDecodeNetworkResponse decodes a synthetic polled batch of 45,000
// connections spread over 450 records.
func BenchmarkDecodeNetworkResponse(b *testing.B) {
	var body strings.Builder
	body.WriteString(`{"logs":[`)
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	for r := range 450 {
		if r > 0 {
			body.WriteByte(',')
		}
		fmt.Fprintf(&body, `{"logged":%q,"nodeId":"n%d","start":%q,"end":%q,"virtualTraffic":[`, stamp, r, stamp, stamp)
		for c := range 100 {
			if c > 0 {
				body.WriteByte(',')
			}
			fmt.Fprintf(&body, `{"proto":6,"src":"100.64.0.1:%d","dst":"100.64.0.2:443","txPkts":12,"txBytes":3456,"rxPkts":7,"rxBytes":890}`, 40000+c)
		}
		body.WriteString("]}")
	}
	body.WriteString("]}")
	data := []byte(body.String())

	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		var resp NetworkResponse
		if err := json.Unmarshal(data, &resp); err != nil {
			b.Fatal(err)
		}
		if len(resp.Logs) != 450 {
			b.Fatal("short decode")
		}
	}
}

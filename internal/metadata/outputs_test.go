package metadata

import (
	"context"
	"encoding/binary"
	"errors"
	"testing"
	"time"
)

func outputFixture(initial OutputState, fail int) (*outputPackets, *int, *OutputState) {
	calls := 0
	state := initial
	field := ""
	p := &outputPackets{}
	p.call = func(_ context.Context, b []byte) (uint32, error) {
		calls++
		if calls == fail {
			return 0, errors.New("USB removed")
		}
		switch b[3] {
		case 10:
			binary.LittleEndian.PutUint16(b[20:], uint16(calls))
		case 11:
			field = string(b[20:])
		case 12:
			v := state.HDMI
			if field == "LutSdiOutEnable" {
				v = state.SDI
			}
			b[20] = 0
			if v {
				b[20] = 1
			}
		case 13:
			if field == "LutSdiOutEnable" {
				state.SDI = b[20] == 1
			} else {
				state.HDMI = b[20] == 1
			}
		default:
			return 0, errors.New("unexpected request")
		}
		return uint32(len(b)), nil
	}
	return p, &calls, &state
}

func TestOutputReadChangeAndNoop(t *testing.T) {
	for _, out := range []string{"hdmi", "sdi"} {
		for _, enabled := range []bool{false, true} {
			initial := OutputState{HDMI: true, SDI: false}
			p, calls, state := outputFixture(initial, 0)
			p.change = &OutputChange{Output: out, Enabled: enabled, Expected: initial, Firmware: "9.0.1", ExpiresAt: time.Now().Add(time.Minute)}
			r := OutputReport{}
			if err := readOrChangeOutputs(context.Background(), p, &r); err != nil {
				t.Fatal(err)
			}
			want := initial
			if out == "hdmi" {
				want.HDMI = enabled
			} else {
				want.SDI = enabled
			}
			if r.Outputs == nil || *r.Outputs != want || *state != want {
				t.Fatalf("wrong state: %+v", r)
			}
			writes, transfers := 1, 15
			if want == initial {
				writes, transfers = 0, 6
			}
			if r.SettingWrites != writes || *calls != transfers {
				t.Fatal("unexpected extra write/transfer", r.SettingWrites, *calls)
			}
		}
	}
	p, calls, _ := outputFixture(OutputState{HDMI: true}, 0)
	r := OutputReport{}
	if err := readOrChangeOutputs(context.Background(), p, &r); err != nil || r.SettingWrites != 0 || *calls != 6 {
		t.Fatal("read wrote settings", err)
	}
}

func TestOutputFailuresNeverRetryOrWriteOtherSettings(t *testing.T) {
	for fail := 1; fail <= 15; fail++ {
		p, calls, _ := outputFixture(OutputState{HDMI: true}, fail)
		p.change = &OutputChange{Output: "sdi", Enabled: true, Expected: OutputState{HDMI: true}, Firmware: "9.0.1", ExpiresAt: time.Now().Add(time.Minute)}
		r := OutputReport{}
		if err := readOrChangeOutputs(context.Background(), p, &r); err == nil || *calls != fail || r.Outputs != nil {
			t.Fatalf("failure %d ignored/retried: calls=%d", fail, *calls)
		}
		if r.SettingWrites > 1 {
			t.Fatal("more than one setting write")
		}
	}
	for _, kind := range []string{"stale", "expired", "unknown"} {
		p, calls, _ := outputFixture(OutputState{HDMI: true}, 0)
		p.change = &OutputChange{Output: "sdi", Enabled: true, Firmware: "9.0.1", ExpiresAt: time.Now().Add(time.Minute)}
		if kind == "expired" {
			p.change.Expected.HDMI = true
			p.change.ExpiresAt = time.Now().Add(-time.Second)
		}
		if kind == "unknown" {
			p.call = func(_ context.Context, b []byte) (uint32, error) {
				*calls++
				if b[3] == 10 {
					binary.LittleEndian.PutUint16(b[20:], 1)
				}
				return uint32(len(b)), nil
			}
		}
		r := OutputReport{}
		if err := readOrChangeOutputs(context.Background(), p, &r); err == nil || r.SettingWrites != 0 {
			t.Fatal("unsafe write", kind, err)
		}
	}
}

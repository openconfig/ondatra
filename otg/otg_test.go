// Copyright 2022 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package otg

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/open-traffic-generator/snappi/gosnappi"
	"github.com/openconfig/ondatra/binding"
	"github.com/openconfig/ondatra/fakebind"
	"github.com/openconfig/testt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	fakeSnappi = new(fakeGosnappi)
	fakeATE    = &fakebind.ATE{
		AbstractATE: &binding.AbstractATE{&binding.Dims{
			Ports: map[string]*binding.Port{"port1": {}},
		}},
		DialOTGFn: func(context.Context, ...grpc.DialOption) (gosnappi.Api, error) {
			return fakeSnappi, nil
		},
	}
	otgAPI = &OTG{ate: fakeATE}
)

func TestFetchConfig(t *testing.T) {
	wantCfg := gosnappi.NewConfig()
	fakeSnappi.config = wantCfg
	gotCfg := otgAPI.FetchConfig(t)
	if wantCfg != gotCfg {
		t.Errorf("FetchConfig got unexpected config %v, want %v", gotCfg, wantCfg)
	}
}

func TestPushConfig(t *testing.T) {
	fakeSnappi.controlState = nil
	wantCfg := gosnappi.NewConfig()
	wantCfg.Ports().Add().SetName("port1")
	otgAPI.PushConfig(t, wantCfg)
	if gotCfg := fakeSnappi.config; wantCfg != gotCfg {
		t.Errorf("PushConfig got unexpected config %v, want %v", gotCfg, wantCfg)
	}
	if got := fakeSnappi.controlState; got != nil {
		t.Errorf("PushConfig got unexpected control state %v, want none", got)
	}
}

func TestPushConfigOpts(t *testing.T) {
	tests := []struct {
		desc       string
		opts       *PushConfigOptions
		noPorts    bool
		wantLinkUp bool
	}{{
		desc:       "nil_opts",
		wantLinkUp: true,
	}, {
		desc:       "empty_opts",
		opts:       &PushConfigOptions{},
		wantLinkUp: true,
	}, {
		desc: "skip_link_up",
		opts: &PushConfigOptions{SkipLinkUp: true},
	}, {
		desc:    "no_ports",
		noPorts: true,
	}}
	for _, test := range tests {
		t.Run(test.desc, func(t *testing.T) {
			fakeSnappi.controlState = nil
			wantCfg := gosnappi.NewConfig()
			if !test.noPorts {
				wantCfg.Ports().Add().SetName("port1")
			}
			otgAPI.PushConfigOpts(t, wantCfg, test.opts)
			if gotCfg := fakeSnappi.config; wantCfg != gotCfg {
				t.Errorf("PushConfigOpts(opts=%+v) got unexpected config %v, want %v", test.opts, gotCfg, wantCfg)
			}
			if !test.wantLinkUp {
				if got := fakeSnappi.controlState; got != nil {
					t.Errorf("PushConfigOpts(opts=%+v) got unexpected control state %v, want none", test.opts, got)
				}
				return
			}
			if fakeSnappi.controlState == nil {
				t.Fatalf("PushConfigOpts(opts=%+v) did not set the port link state, want %v", test.opts, gosnappi.StatePortLinkState.UP)
			}
			if got, want := fakeSnappi.controlState.Port().Link().State(), gosnappi.StatePortLinkState.UP; got != want {
				t.Errorf("PushConfigOpts(opts=%+v) got unexpected port link state %v, want %v", test.opts, got, want)
			}
		})
	}
}

func TestPushConfigOptsLinkUpError(t *testing.T) {
	tests := []struct {
		desc string
		err  error
	}{{
		desc: "plain_error",
		err:  errors.New("link up failed"),
	}, {
		desc: "grpc_status_error",
		err:  status.Error(codes.Internal, "link up failed"),
	}, {
		desc: "gosnappi_error_without_code",
		err:  gosnappi.NewError().SetErrors([]string{"link up failed"}),
	}}
	for _, test := range tests {
		t.Run(test.desc, func(t *testing.T) {
			fakeSnappi.controlStateErr = test.err
			defer func() { fakeSnappi.controlStateErr = nil }()
			cfg := gosnappi.NewConfig()
			cfg.Ports().Add().SetName("port1")
			gotErr := testt.ExpectFatal(t, func(t testing.TB) {
				otgAPI.PushConfigOpts(t, cfg, nil)
			})
			if wantErr := "failed to set port link state up"; !strings.Contains(gotErr, wantErr) {
				t.Errorf("PushConfigOpts with link-up error %v got unexpected err %q, want err containing %q", test.err, gotErr, wantErr)
			}
		})
	}
}

func TestPushConfigOptsLinkUpUnimplemented(t *testing.T) {
	tests := []struct {
		desc string
		err  error
	}{{
		desc: "grpc_status_error",
		err:  status.Error(codes.Unimplemented, "got unimplemented control state request"),
	}, {
		desc: "gosnappi_error",
		err: gosnappi.NewError().
			SetCode(int32(codes.Unimplemented)).
			SetErrors([]string{"got unimplemented control state request"}),
	}}
	for _, test := range tests {
		t.Run(test.desc, func(t *testing.T) {
			fakeSnappi.controlState = nil
			fakeSnappi.controlStateErr = test.err
			defer func() { fakeSnappi.controlStateErr = nil }()
			wantCfg := gosnappi.NewConfig()
			wantCfg.Ports().Add().SetName("port1")
			otgAPI.PushConfigOpts(t, wantCfg, nil)
			if gotCfg := fakeSnappi.config; wantCfg != gotCfg {
				t.Errorf("PushConfigOpts with link-up error %v got unexpected config %v, want %v", test.err, gotCfg, wantCfg)
			}
			if fakeSnappi.controlState == nil {
				t.Errorf("PushConfigOpts with link-up error %v did not attempt to set the port link state", test.err)
			}
		})
	}
}

func TestPushConfigBadPortName(t *testing.T) {
	cfg := gosnappi.NewConfig()
	cfg.Ports().Add().SetName("port3")
	gotErr := testt.ExpectFatal(t, func(t testing.TB) {
		otgAPI.PushConfig(t, cfg)
	})
	if wantErr := "not one of the ATE ports"; !strings.Contains(gotErr, wantErr) {
		t.Errorf("PushConfig got unexpected err %s, want err containing %s", gotErr, wantErr)
	}
}

func TestStartProtocols(t *testing.T) {
	fakeSnappi.controlState = nil
	otgAPI.StartProtocols(t)
	if got, want := fakeSnappi.controlState.Protocol().All().State(), gosnappi.StateProtocolAllState.START; got != want {
		t.Errorf("StartProtocols got unexpected protocol state %v, want %v", got, want)
	}
}

func TestStopProtocols(t *testing.T) {
	fakeSnappi.controlState = nil
	otgAPI.StopProtocols(t)
	if got, want := fakeSnappi.controlState.Protocol().All().State(), gosnappi.StateProtocolAllState.STOP; got != want {
		t.Errorf("StopProtocols got unexpected protocol state %v, want %v", got, want)
	}
}

func TestStartTraffic(t *testing.T) {
	fakeSnappi.controlState = nil
	otgAPI.StartTraffic(t)
	if got, want := fakeSnappi.controlState.Traffic().FlowTransmit().State(), gosnappi.StateTrafficFlowTransmitState.START; got != want {
		t.Errorf("StartTraffic got unexpected transmit state %v, want %v", got, want)
	}
}

func TestStopTraffic(t *testing.T) {
	fakeSnappi.controlState = nil
	otgAPI.StopTraffic(t)
	if got, want := fakeSnappi.controlState.Traffic().FlowTransmit().State(), gosnappi.StateTrafficFlowTransmitState.STOP; got != want {
		t.Errorf("StopTraffic got unexpected transmit state %v, want %v", got, want)
	}
}

func TestSetControlState(t *testing.T) {
	fakeSnappi.controlState = nil
	want := gosnappi.NewControlState()
	otgAPI.SetControlState(t, want)
	if got := fakeSnappi.controlState; got != want {
		t.Errorf("TestSetControlState got unexpected control state %v, want %v", got, want)
	}
}

func TestSetControlAction(t *testing.T) {
	fakeSnappi.controlAction = nil
	want := gosnappi.NewControlAction()
	otgAPI.SetControlAction(t, want)
	if got := fakeSnappi.controlAction; got != want {
		t.Errorf("SetControlAction got unexpected control action %v, want %v", got, want)
	}
}

func TestGetCapture(t *testing.T) {
	want := gosnappi.NewCaptureRequest().SetPortName("port1")
	otgAPI.GetCapture(t, want)
	if got := fakeSnappi.captureReq; got != want {
		t.Errorf("GetCapture got unexpected request %v, want %v", got, want)
	}
}

type fakeGosnappi struct {
	gosnappi.Api
	config          gosnappi.Config
	controlState    gosnappi.ControlState
	controlStateErr error
	controlAction   gosnappi.ControlAction
	captureReq      gosnappi.CaptureRequest
}

func (fg *fakeGosnappi) GetConfig() (gosnappi.Config, error) {
	return fg.config, nil
}

func (fg *fakeGosnappi) SetConfig(cfg gosnappi.Config) (gosnappi.Warning, error) {
	fg.config = cfg
	return gosnappi.NewWarning(), nil
}

func (fg *fakeGosnappi) SetControlState(state gosnappi.ControlState) (gosnappi.Warning, error) {
	fg.controlState = state
	return gosnappi.NewWarning(), fg.controlStateErr
}

func (fg *fakeGosnappi) SetControlAction(action gosnappi.ControlAction) (gosnappi.ControlActionResponse, error) {
	fg.controlAction = action
	return gosnappi.NewControlActionResponse(), nil
}

func (fg *fakeGosnappi) GetCapture(request gosnappi.CaptureRequest) ([]byte, error) {
	fg.captureReq = request
	return nil, nil
}

package config

import "testing"

// 所有监听服务共用 BindAddr，地址由 BindAddr + 各自端口拼出；Host 字段已移除。
func TestBootstrapAddrs(t *testing.T) {
	cases := []struct {
		name    string
		bind    string
		wantSvc string
		wantRPC string
	}{
		{name: "显式绑定", bind: "0.0.0.0", wantSvc: "0.0.0.0:58081", wantRPC: "0.0.0.0:57081"},
		{name: "回环绑定", bind: "127.0.0.1", wantSvc: "127.0.0.1:58081", wantRPC: "127.0.0.1:57081"},
		{name: "空绑定", bind: "", wantSvc: ":58081", wantRPC: ":57081"},
		{name: "IPv6", bind: "::1", wantSvc: "[::1]:58081", wantRPC: "[::1]:57081"},
	}
	for _, tc := range cases {
		b := BootstrapConfiguration{
			BindAddr:  tc.bind,
			Service:   ServiceInfo{Port: 58081},
			RpcServer: RPCServiceInfo{Port: 57081},
		}
		if got := b.ServiceAddr(); got != tc.wantSvc {
			t.Errorf("%s: ServiceAddr = %q, want %q", tc.name, got, tc.wantSvc)
		}
		if got := b.RPCAddr(); got != tc.wantRPC {
			t.Errorf("%s: RPCAddr = %q, want %q", tc.name, got, tc.wantRPC)
		}
	}
}

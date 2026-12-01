package config

import (
	"testing"

	"github.com/BurntSushi/toml"
)

// 服务端配置统一收在 [Server] 一级表下；BindAddr 共享，各服务只配端口。
func TestServerSubtables(t *testing.T) {
	const raw = `
[Server]
BindAddr = '0.0.0.0'

[Server.Service]
Port = 58081
Timeout = 45000
CallbackUrl = 'http://host.docker.internal:58081'

[Server.WebServer]
Port = 3000
Timeout = 120

[Server.RpcServer]
Port = 57081

[Server.WebUI]
BuildPath = '/opt/iotserver/ui'
`
	var cfg ConfigurationStruct
	if _, err := toml.Decode(raw, &cfg); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if got := cfg.Server.ServiceAddr(); got != "0.0.0.0:58081" {
		t.Fatalf("ServiceAddr = %q", got)
	}
	if cfg.Server.Service.CallbackUrl != "http://host.docker.internal:58081" {
		t.Fatalf("CallbackUrl = %q", cfg.Server.Service.CallbackUrl)
	}
	if got := cfg.Server.WebAddr(); got != "0.0.0.0:3000" {
		t.Fatalf("WebAddr = %q", got)
	}
	if got := cfg.Server.RPCAddr(); got != "0.0.0.0:57081" {
		t.Fatalf("RPCAddr = %q", got)
	}
	if got := cfg.WebBuildPath(); got != "/opt/iotserver/ui" {
		t.Fatalf("WebBuildPath = %q", got)
	}
	bs := cfg.GetBootstrap()
	if bs.BindAddr != "0.0.0.0" || bs.ServiceAddr() != "0.0.0.0:58081" || bs.RPCAddr() != "0.0.0.0:57081" {
		t.Fatalf("GetBootstrap 未带出服务端配置: %+v", bs)
	}
}

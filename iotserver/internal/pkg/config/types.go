/*******************************************************************************
 * Copyright 2020 Intel Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except
 * in compliance with the License. You may obtain a copy of the License at
 *
 * http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software distributed under the License
 * is distributed on an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express
 * or implied. See the License for the specific language governing permissions and limitations under
 * the License.
 *******************************************************************************/
package config

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// ServiceInfo contains configuration settings necessary for the basic operation of any EdgeX service.
type ServiceInfo struct {
	// BootTimeout indicates, in milliseconds, how long the service will retry connecting to upstream dependencies
	// before giving up. Default is 30,000.
	BootTimeout int
	// Health check interval
	CheckInterval string
	// Port is the HTTP port of the service.
	Port int
	// StartupMsg specifies a string to log once service
	// initialization and startup is completed.
	StartupMsg string
	// MaxResultCount specifies the maximum size list supported
	// in response to REST calls to other services.
	MaxResultCount int
	// Timeout specifies a timeout (in milliseconds) for
	// processing REST calls from other services.
	Timeout int
	// CallbackToken eKuiper 回调平台的共享密钥。非空时回调请求必须携带
	// 请求头 X-Callback-Token，否则拒绝。默认空=不校验（与历史行为一致）。
	CallbackToken string
	// CallbackUrl 本服务对外可被 eKuiper 回调的基地址（形如 http://iotserver-core:58081）。
	// eKuiper 规则的动作需要回调平台（告警上报、场景触发执行），容器内需要用服务名/可达地址；
	// 留空则使用 CallbackBaseUrlDefault（容器编排的默认服务名）。
	CallbackUrl string
}

// CallbackBaseUrlDefault eKuiper 回调平台的默认基地址（docker-compose 中的服务名）
const CallbackBaseUrlDefault = "http://iotserver-core:58081"

// CallbackBaseUrl 返回 eKuiper 回调平台的基地址（未配置时用默认服务名）
func (s ServiceInfo) CallbackBaseUrl() string {
	if strings.TrimSpace(s.CallbackUrl) != "" {
		return strings.TrimRight(strings.TrimSpace(s.CallbackUrl), "/")
	}
	return CallbackBaseUrlDefault
}

// ConfigProviderInfo defines the type and location (via host/port) of the desired configuration provider (e.g. Consul, Eureka)
type ConfigProviderInfo struct {
	Host string
	Port int
	Type string
}

// RegistryInfo defines the type and location (via host/port) of the desired service registry (e.g. Consul, Eureka)
type RegistryInfo struct {
	Host string
	Port int
	Type string
}

// ClientInfo provides the host and port of another service in the eco-system.
type ClientInfo struct {
	// Host is the hostname or IP address of a service.
	Host string
	// Port defines the port on which to access a given service
	Port int
	// Protocol indicates the protocol to use when accessing a given service
	Protocol string
	// 是否启用tls
	UseTLS bool
	// ca cert
	CertFilePath string
}

func (c ClientInfo) Address() string {
	lower := strings.ToLower(c.Protocol)
	if lower == "http" {
		return c.Url()
	} else if lower == "grpc" {
		return c.RpcUrl()
	}
	return ""
}

func (c ClientInfo) Url() string {
	return fmt.Sprintf("%s://%s:%v", c.Protocol, c.Host, c.Port)
}

func (c ClientInfo) RpcUrl() string {
	return fmt.Sprintf("%s:%v", c.Host, c.Port)
}

// SecretStoreInfo encapsulates configuration properties used to create a SecretClient.
type SecretStoreInfo struct {
	Host           string
	Port           int
	Path           string
	Protocol       string
	Namespace      string
	RootCaCertPath string
	ServerName     string
	//Authentication          types.AuthenticationInfo
	Authentication          AuthenticationInfo
	AdditionalRetryAttempts int
	RetryWaitPeriod         string
	// TokenFile provides a location to a token file.
	TokenFile string
}

type Database struct {
	Type       string
	Timeout    int
	Host       string
	Port       int
	Name       string
	DataSource string
	Cluster    []string
	Username   string
	Password   string
	// BaseURL / Token 仅 iotp 使用：HTTP 地址（如 http://host:8080）与 Bearer 令牌。
	BaseURL string
	Token   string
}

// IotpDatabaseName 返回 iotp 库名（Name 复用为库名），缺省 iotserver。
func (d Database) IotpDatabaseName() string {
	if name := strings.TrimSpace(d.Name); name != "" {
		return name
	}
	return "iotserver"
}

// IotpTimeout 返回 iotp 请求超时；Timeout 单位为毫秒，<=0 用 10 秒。
func (d Database) IotpTimeout() time.Duration {
	if d.Timeout > 0 {
		return time.Duration(d.Timeout) * time.Millisecond
	}
	return 10 * time.Second
}

// Credentials encapsulates username-password attributes.
type Credentials struct {
	Username string
	Password string
}

// CertKeyPair encapsulates public certificate/private key pair for an SSL certificate
type CertKeyPair struct {
	Cert string
	Key  string
}

// InsecureSecrets is used to hold the secrets stored in the configuration
type InsecureSecrets map[string]InsecureSecretsInfo

// InsecureSecretsInfo encapsulates info used to retrieve insecure secrets
type InsecureSecretsInfo struct {
	Path    string
	Secrets map[string]string
}

// rpc server info
type RPCServiceInfo struct {
	// Port RPC 端口；监听地址统一取 [Server].BindAddr。
	Port     int
	UseTLS   bool
	CertFile string
	KeyFile  string
	// 服务器响应超时时间，单位为毫秒
	Timeout      int
	LimitSetting LimitSetting
}

type LimitSetting struct {
	LimitTime int64 // 发放的间隔时间
	Burst     int   // 发放的个数
}

// BootstrapConfiguration defines the configuration elements required by the bootstrap.
type BootstrapConfiguration struct {
	// BindAddr 所有监听服务共用的绑定地址（来自 [Server].BindAddr）。
	BindAddr    string
	Clients     map[string]ClientInfo
	Service     ServiceInfo
	RpcServer   RPCServiceInfo
	Config      ConfigProviderInfo
	Registry    RegistryInfo
	SecretStore SecretStoreInfo
}

// ServiceAddr 返回核心 HTTP 服务的监听地址。
func (b BootstrapConfiguration) ServiceAddr() string {
	return net.JoinHostPort(strings.TrimSpace(b.BindAddr), strconv.Itoa(b.Service.Port))
}

// RPCAddr 返回驱动 RPC 服务的监听地址。
func (b BootstrapConfiguration) RPCAddr() string {
	return net.JoinHostPort(strings.TrimSpace(b.BindAddr), strconv.Itoa(b.RpcServer.Port))
}

// test!!!
// AuthenticationInfo contains authentication information to be used when communicating with an HTTP based provider
type AuthenticationInfo struct {
	AuthType  string
	AuthToken string
}

/*******************************************************************************
 * Copyright 2017 Dell Inc.
 * Copyright (c) 2019 Intel Corporation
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
package initialize

import (
	"context"
	"github.com/gin-gonic/gin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
	"iotserver/internal/dtos"
	"iotserver/internal/iotserver/core/application"
	"iotserver/internal/iotserver/core/application/alertcentreapp"
	"iotserver/internal/iotserver/core/application/auditlogapp"
	"iotserver/internal/iotserver/core/application/categorytemplate"
	"iotserver/internal/iotserver/core/application/collectapp"
	"iotserver/internal/iotserver/core/application/deviceapp"
	"iotserver/internal/iotserver/core/application/dmi"
	"iotserver/internal/iotserver/core/application/docapp"
	"iotserver/internal/iotserver/core/application/driverapp"
	"iotserver/internal/iotserver/core/application/driverserviceapp"
	"iotserver/internal/iotserver/core/application/edgeingest"
	"iotserver/internal/iotserver/core/application/gatewayapp"
	"iotserver/internal/iotserver/core/application/gatewayingest"
	"iotserver/internal/iotserver/core/application/homepageapp"
	"iotserver/internal/iotserver/core/application/iotpcollectorapp"
	"iotserver/internal/iotserver/core/application/iotpsync"
	"iotserver/internal/iotserver/core/application/languagesdkapp"
	"iotserver/internal/iotserver/core/application/messageapp"
	"iotserver/internal/iotserver/core/application/messagestore"
	"iotserver/internal/iotserver/core/application/monitor"
	"iotserver/internal/iotserver/core/application/persistence"
	"iotserver/internal/iotserver/core/application/pluginapp"
	"iotserver/internal/iotserver/core/application/productapp"
	"iotserver/internal/iotserver/core/application/quicknavigationapp"
	"iotserver/internal/iotserver/core/application/resourceapp"
	"iotserver/internal/iotserver/core/application/ruleengineapp"
	"iotserver/internal/iotserver/core/application/sceneapp"
	"iotserver/internal/iotserver/core/application/solutionapp"
	"iotserver/internal/iotserver/core/application/tenantapp"
	"iotserver/internal/iotserver/core/application/thingmodelapp"
	"iotserver/internal/iotserver/core/application/thingmodeltemplate"
	"iotserver/internal/iotserver/core/application/thingsapp"
	"iotserver/internal/iotserver/core/application/unittemplate"
	"iotserver/internal/iotserver/core/application/userapp"
	"iotserver/internal/iotserver/core/config"
	"iotserver/internal/iotserver/core/container"
	"iotserver/internal/iotserver/core/controller/rpcserver/driverserver"
	interfaces "iotserver/internal/iotserver/core/interface"
	"iotserver/internal/iotserver/core/route"
	"iotserver/internal/pkg/constants"
	pkgContainer "iotserver/internal/pkg/container"
	"iotserver/internal/pkg/cos"
	"iotserver/internal/pkg/crontab"
	"iotserver/internal/pkg/di"
	"iotserver/internal/pkg/handlers"
	"iotserver/internal/pkg/logger"
	"iotserver/internal/pkg/startup"
	"iotserver/internal/tools/edgectl"
	"iotserver/internal/tools/ekuiperclient"
	"iotserver/internal/tools/gatewaymqtt"
	"iotserver/internal/tools/hpcloudclient"
	tenantplugin "iotserver/internal/tools/sqldb/tenant"
	"iotserver/internal/tools/streamclient"
	"strings"
	"sync"
)

// Bootstrap contains references to dependencies required by the BootstrapHandler.
type Bootstrap struct {
	router *gin.Engine
}

// NewBootstrap is a factory method that returns an initialized Bootstrap receiver struct.
func NewBootstrap(router *gin.Engine) *Bootstrap {
	return &Bootstrap{
		router: router,
	}
}

func (b *Bootstrap) BootstrapHandler(ctx context.Context, wg *sync.WaitGroup, _ startup.Timer, dic *di.Container) bool {

	configuration := container.ConfigurationFrom(dic.Get)
	lc := pkgContainer.LoggingClientFrom(dic.Get)

	// 多租户隔离策略固定为 warn：带租户上下文的查询照常按 tenant_id 隔离；
	// 未带上下文的调用不过滤，仅打告警日志。必须在任何数据库访问之前设置。
	tenantplugin.SetPolicy(tenantplugin.PolicyWarn, lc)
	lc.Infof("多租户隔离策略: warn（未带租户上下文的调用不过滤，仅告警）")

	if !b.initClient(ctx, wg, dic, configuration, lc) {
		return false
	}

	if !initApp(ctx, configuration, dic) {
		return false
	}

	// rpc 服务
	if ok := initRPCServer(ctx, wg, dic); !ok {
		return false
	}
	lc.Infof("init rpc server")

	// http 路由
	route.LoadRestRoutes(b.router, dic)

	// 业务逻辑
	application.InitSchedule(dic, lc)

	wg.Add(1)
	go func() {
		defer wg.Done()

		<-ctx.Done()
		crontab.Stop()
	}()

	return true
}

func (b *Bootstrap) initClient(ctx context.Context, wg *sync.WaitGroup, dic *di.Container, configuration *config.ConfigurationStruct, lc logger.LoggingClient) bool {

	appMode, err := dmi.New(dic, ctx, wg, dtos.DriverConfigManage{
		DockerManageConfig: dtos.DockerManageConfig{
			ContainerConfigPath: configuration.DockerManage.ContainerConfigPath,
			DockerApiVersion:    configuration.DockerManage.DockerApiVersion,
			DockerRunMode:       constants.NetworkModeHost,
			DockerSelfName:      constants.CoreServiceName,
			Privileged:          configuration.DockerManage.Privileged,
		},
	})
	if err != nil {
		lc.Error("create driver model interface error %v", err)
		return false
	}

	dic.Update(di.ServiceConstructorMap{
		interfaces.DriverModelInterfaceName: func(get di.Get) interface{} {
			return appMode
		},
	})
	homePageApp := homepageapp.NewHomePageApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.HomePageAppName: func(get di.Get) interface{} {
			return homePageApp
		},
	})

	languageApp := languagesdkapp.NewLanguageSDKApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.LanguageSDKAppName: func(get di.Get) interface{} {
			return languageApp
		},
	})

	monitorApp := monitor.NewMonitor(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.MonitorAppName: func(get di.Get) interface{} {
			return monitorApp
		},
	})

	streamClient := streamclient.NewStreamClient(lc)
	dic.Update(di.ServiceConstructorMap{
		pkgContainer.StreamClientName: func(get di.Get) interface{} {
			return streamClient
		},
	})

	driverApp := driverapp.NewDriverApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.DriverAppName: func(get di.Get) interface{} {
			return driverApp
		},
	})

	driverServiceApp := driverserviceapp.NewDriverServiceApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.DriverServiceAppName: func(get di.Get) interface{} {
			return driverServiceApp
		},
	})

	pluginApp := pluginapp.New(dic)
	dic.Update(di.ServiceConstructorMap{
		container.PluginAppName: func(get di.Get) interface{} {
			return pluginApp
		},
	})

	productApp := productapp.NewProductApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.ProductAppName: func(get di.Get) interface{} {
			return productApp
		},
	})

	thingModelApp := thingmodelapp.NewThingModelApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.ThingModelAppName: func(get di.Get) interface{} {
			return thingModelApp
		},
	})

	deviceApp := deviceapp.NewDeviceApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.DeviceItfName: func(get di.Get) interface{} {
			return deviceApp
		},
	})

	alertCentreApp := alertcentreapp.NewAlertCentreApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.AlertRuleAppName: func(get di.Get) interface{} {
			return alertCentreApp
		},
	})

	cosApp := cos.NewCos("", "", "")
	dic.Update(di.ServiceConstructorMap{
		container.CosAppName: func(get di.Get) interface{} {
			return cosApp
		},
	})

	categoryTemplateApp := categorytemplate.NewCategoryTemplateApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.CategoryTemplateAppName: func(get di.Get) interface{} {
			return categoryTemplateApp
		},
	})

	unitTemplateApp := unittemplate.NewUnitTemplateApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.UnitTemplateAppName: func(get di.Get) interface{} {
			return unitTemplateApp
		},
	})

	docsApp := docapp.NewDocsApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.DocsAppName: func(get di.Get) interface{} {
			return docsApp
		},
	})

	quickNavigationApp := quicknavigationapp.NewQuickNavigationApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.QuickNavigationAppName: func(get di.Get) interface{} {
			return quickNavigationApp
		},
	})

	thingModelTemplateApp := thingmodeltemplate.NewThingModelTemplateApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.ThingModelTemplateAppName: func(get di.Get) interface{} {
			return thingModelTemplateApp
		},
	})

	hpcloudServiceApp := hpcloudclient.NewHpcloud(lc)
	dic.Update(di.ServiceConstructorMap{
		container.HpcServiceAppName: func(get di.Get) interface{} {
			return hpcloudServiceApp
		},
	})

	ekuiperApp := ekuiperclient.New(configuration.Clients["Ekuiper"].Address(), lc)
	dic.Update(di.ServiceConstructorMap{
		container.EkuiperAppName: func(get di.Get) interface{} {
			return ekuiperApp
		},
	})

	persistItf := persistence.NewPersistApp(dic)
	dic.Update(di.ServiceConstructorMap{
		container.PersistItfName: func(get di.Get) interface{} {
			return persistItf
		},
	})

	userItf := userapp.New(dic)
	// 系统管理相关表：自动建表 + 初始化数据
	if err := userItf.MigrateSystemData(); err != nil {
		lc.Errorf("init system manage tables error %v", err)
		return false
	}
	// 加载 JWT 签名密钥
	userItf.InitJwtKey()
	dic.Update(di.ServiceConstructorMap{
		container.UserItfName: func(get di.Get) interface{} {
			return userItf
		},
	})

	// 审查日志：异步批量写入（中间件/登录链路入队）+ 每 6 小时过期清理
	auditLogApp := auditlogapp.New(dic)
	dic.Update(di.ServiceConstructorMap{
		container.AuditLogAppName: func(get di.Get) interface{} {
			return auditLogApp
		},
	})

	// 高级能力 - 资源管理
	resourceItf := resourceapp.New(dic)
	dic.Update(di.ServiceConstructorMap{
		container.ResourceItfName: func(get di.Get) interface{} {
			return resourceItf
		},
	})

	// things 平台集成：必须在租户/网关应用之前注册，供它们同步项目/网关。
	thingsItf := thingsapp.New(dic)
	dic.Update(di.ServiceConstructorMap{
		container.ThingsItfName: func(get di.Get) interface{} {
			return thingsItf
		},
	})
	// 后台定期对账：things 未启用时自身会跳过。
	thingsItf.Start(ctx)

	// 平台管理 - 租户
	tenantItf := tenantapp.New(dic)
	dic.Update(di.ServiceConstructorMap{
		container.TenantItfName: func(get di.Get) interface{} {
			return tenantItf
		},
	})

	// 设备接入 - 网关管理（第三方工业网关）
	gatewayItf := gatewayapp.New(dic)
	dic.Update(di.ServiceConstructorMap{
		container.GatewayItfName: func(get di.Get) interface{} {
			return gatewayItf
		},
	})

	// 设备接入 - 方案（行业模板一键应用）
	machineTemplateItf := solutionapp.New(dic)
	dic.Update(di.ServiceConstructorMap{
		container.SolutionItfName: func(get di.Get) interface{} {
			return machineTemplateItf
		},
	})

	// eKuiper 回调鉴权密钥（未配置时不校验）
	dtos.SetCallbackToken(configuration.Server.Service.CallbackToken)
	// 回调地址格式校验：配错时立即暴露，而不是等到下发规则才失败
	if callbackUrl := configuration.Server.Service.CallbackUrl; strings.TrimSpace(callbackUrl) != "" {
		if !strings.HasPrefix(callbackUrl, "http://") && !strings.HasPrefix(callbackUrl, "https://") {
			lc.Errorf("invalid Server.Service.CallbackUrl %q: must start with http:// or https://", callbackUrl)
			return false
		}
	}

	// 高级能力 - 规则引擎（闭包外构造：构造函数内部会访问 dic）
	ruleEngineItf := ruleengineapp.New(dic)
	dic.Update(di.ServiceConstructorMap{
		container.RuleEngineItfName: func(get di.Get) interface{} {
			return ruleEngineItf
		},
	})

	// 高级能力 - 场景联动（闭包外构造：构造函数内部会访问 dic）
	sceneItf := sceneapp.New(dic)
	dic.Update(di.ServiceConstructorMap{
		container.SceneItfName: func(get di.Get) interface{} {
			return sceneItf
		},
	})

	// eKuiper 流的创建统一由 initApp 的后台重试负责，避免两个入口各试一次。
	messageItf := messageapp.NewMessageApp(dic)
	dic.Update(di.ServiceConstructorMap{
		container.MessageItfName: func(get di.Get) interface{} {
			return messageItf
		},
	})

	messageStoreItf := messagestore.NewMessageStore(dic)
	dic.Update(di.ServiceConstructorMap{
		container.MessageStoreItfName: func(get di.Get) interface{} {
			return messageStoreItf
		},
	})

	// iotp 元数据同步：产品/物模型 → 库表字段，设备 → 设备实例。
	// 未在 [Databases.Data] 配置 iotp BaseURL 时为 no-op，平台行为不变。
	iotpSync := iotpsync.New(dic)
	dic.Update(di.ServiceConstructorMap{
		container.IotpSyncItfName: func(get di.Get) interface{} {
			return iotpSync
		},
	})
	// 网关/设备归属对账：启动后补一次，之后定期执行（仅 Type=iotp 时真正启用）。
	iotpSync.Start(ctx)

	// iotp 多节点采集：逐节点订阅 ingest/<db>/json，转成 MessageBus 写入内部总线。
	// [Databases.Data].BaseURL 为空时为 no-op。
	iotpCollector := iotpcollectorapp.New(dic)
	dic.Update(di.ServiceConstructorMap{
		container.IotpCollectorItfName: func(get di.Get) interface{} {
			return iotpCollector
		},
	})
	iotpCollector.Start(ctx)

	// 设备级采集配置：点位按产品物模型生成；当前只保存到平台。
	collectApp := collectapp.NewCollectApp(ctx, dic)
	dic.Update(di.ServiceConstructorMap{
		container.CollectConfigItfName: func(get di.Get) interface{} {
			return collectApp
		},
	})
	// 软网关/设备在线状态：以采集引擎实时点位的新鲜度为准，定期回写状态字段。
	collectApp.StartStatusSync(ctx)
	// 删除软网关后的采集引擎资源清理：后台重试，避免删除操作等待引擎。
	collectApp.StartCleanupWorker(ctx)
	// 设备级 measurement：按产品自动修正引擎里每台设备的目标 iotp 表。
	collectApp.StartMeasurementSync(ctx)

	// 网关接入服务：订阅 iot/up/+/... 接收第三方工业网关的上行数据与心跳。
	// MQTT 连接失败不阻断启动（网关接入属于可选能力，其余功能照常可用）。
	gatewayIngest := gatewayingest.New(dic)
	if err := gatewayIngest.Start(); err != nil {
		lc.Errorf("网关接入服务启动失败（不影响其它功能）: %v", err)
	} else {
		lc.Infof("网关接入服务已启动，订阅主题: %s+/+", gatewaymqtt.TopicPrefixUp)
	}

	// 参考系统接入服务（iotddc / things）：订阅 /edge/... 兼容其上行协议。
	// 与自有网关协议并存、互不影响，MQTT 连接失败同样不阻断启动。
	edgeIngest := edgeingest.New(dic)
	if err := edgeIngest.Start(); err != nil {
		lc.Errorf("参考系统接入服务启动失败（不影响其它功能）: %v", err)
	} else {
		lc.Infof("参考系统接入服务已启动（按已登记网关逐个订阅，详见随后的「订阅已对齐」日志）")
	}

	// 参考系统控制通道：重启 / 标签树 / 属性写。实测 things 的 1883 端口承接这些管理命令，
	// 与上行（EdgeIngest.Broker）分开配置；连接失败不阻断启动。
	edgeUser, edgePass := configuration.Integrations.EdgeIngest.Credentials(configuration.MessageQueue)
	edgeCtl := edgectl.New(configuration.Integrations.EdgeIngest.ControlBrokerURL(configuration.MessageQueue), edgeUser, edgePass, lc)
	if err := edgeCtl.Start(); err != nil {
		lc.Errorf("参考系统控制通道启动失败（网关控制不可用）: %v", err)
	}
	dic.Update(di.ServiceConstructorMap{
		container.EdgeCtlName: func(get di.Get) interface{} {
			return edgeCtl
		},
		// 供「同步设备」把网关设备树对齐进设备管理
		container.EdgeIngestName: func(get di.Get) interface{} {
			return edgeIngest
		},
	})
	return true
}

func initRPCServer(ctx context.Context, wg *sync.WaitGroup, dic *di.Container) bool {
	lc := pkgContainer.LoggingClientFrom(dic.Get)
	_, err := handlers.NewRPCServer(ctx, wg, dic, func(serve *grpc.Server) {
		driverserver.RegisterRPCService(lc, dic, serve)
		reflection.Register(serve)
	})
	if err != nil {
		lc.Errorf("initRPCServer err:%v", err)
		return false
	}
	return true
}

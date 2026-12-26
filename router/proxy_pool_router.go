package router

import (
	"net/http"

	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
)

type proxyPoolRoute struct {
	method     string
	path       string
	permission authz.Permission
	handler    func(*gin.Context)
}

var proxyPoolRoutes = []proxyPoolRoute{
	{http.MethodGet, "/", authz.ProxyPoolRead, controller.ListProxyPoolProxies},
	{http.MethodPost, "/", authz.ProxyPoolWrite, controller.CreateProxyPoolProxy},
	{http.MethodPost, "/batch", authz.ProxyPoolWrite, controller.BatchCreateProxyPoolProxies},
	{http.MethodDelete, "/all", authz.ProxyPoolWrite, controller.DeleteAllProxyPoolProxies},
	{http.MethodDelete, "/batch", authz.ProxyPoolWrite, controller.BatchDeleteProxyPoolProxies},
	{http.MethodPut, "/:id", authz.ProxyPoolWrite, controller.UpdateProxyPoolProxy},
	{http.MethodDelete, "/:id", authz.ProxyPoolWrite, controller.DeleteProxyPoolProxy},
	{http.MethodPost, "/:id/test", authz.ProxyPoolWrite, controller.TestProxyPoolProxy},
	{http.MethodGet, "/:id/detail", authz.ProxyPoolRead, controller.GetProxyPoolProxyDetail},
	{http.MethodPost, "/:id/unassign", authz.ProxyPoolWrite, controller.UnassignProxyPoolProxy},
	{http.MethodGet, "/channels", authz.ProxyPoolRead, controller.ListProxyPoolChannels},
	{http.MethodGet, "/channels/:id/detail", authz.ProxyPoolRead, controller.GetProxyChannelDetail},
	{http.MethodGet, "/public-lists", authz.ProxyPoolRead, controller.ListProxyPoolPublicLists},
	{http.MethodPost, "/channels/:id/assign-manual", authz.ProxyPoolWrite, controller.AssignProxyPoolManual},
	{http.MethodGet, "/assignments", authz.ProxyPoolRead, controller.ListProxyPoolAssignments},
	{http.MethodPost, "/assign", authz.ProxyPoolWrite, controller.AutoAssignProxyPool},
	{http.MethodPost, "/rebalance", authz.ProxyPoolWrite, controller.RebalanceAllProxyPoolChannels},
	{http.MethodDelete, "/assignments", authz.ProxyPoolWrite, controller.ClearProxyPoolAssignments},
	{http.MethodPost, "/channels/:id/clear", authz.ProxyPoolWrite, controller.ClearChannelProxyPoolAssignments},
	{http.MethodPost, "/channels/:id/psiphon", authz.ProxyPoolWrite, controller.AssignChannelPsiphon},
	{http.MethodPost, "/channels/:id/psiphon/rotate", authz.ProxyPoolWrite, controller.RotateChannelPsiphon},
	{http.MethodDelete, "/channels/:id/events", authz.ProxyPoolWrite, controller.ClearProxyPoolEvents},
	{http.MethodDelete, "/events", authz.ProxyPoolWrite, controller.ClearProxyPoolEvents},
	{http.MethodPost, "/vpngate/refresh", authz.ProxyPoolWrite, controller.RefreshVPNGateFeed},
	{http.MethodPost, "/vpngate/slots/:index/refresh", authz.ProxyPoolWrite, controller.RefreshVPNGateSlot},
	{http.MethodPost, "/tor/start", authz.ProxyPoolWrite, controller.StartManagedTor},
	{http.MethodPost, "/tor/stop", authz.ProxyPoolWrite, controller.StopManagedTor},
	{http.MethodGet, "/tor/status", authz.ProxyPoolRead, controller.GetManagedTorStatus},
	{http.MethodGet, "/sources", authz.ProxyPoolRead, controller.ListProxySources},
	{http.MethodPost, "/sources/refresh", authz.ProxyPoolWrite, controller.RefreshProxySourceInventory},
	{http.MethodGet, "/cloudflare-worker/script", authz.ProxyPoolRead, controller.GetCloudflareWorkerScript},
	{http.MethodGet, "/cloudflare-script", authz.ProxyPoolRead, controller.GetCloudflareWorkerScript},
	{http.MethodPost, "/cloudflare-worker/deploy", authz.ProxyPoolWrite, controller.DeployCloudflareWorkerProxy},
	{http.MethodPost, "/deploy-cloudflare-worker", authz.ProxyPoolWrite, controller.DeployCloudflareWorkerProxy},
	{http.MethodGet, "/usage-stats", authz.ProxyPoolRead, controller.GetProxyPoolUsageStats},
}

// registerProxyPoolRoutes wires the admin-only Proxy Pool API. Every route
// sits behind the admin dashboard session check and a per-resource permission
// so delegated admins can be granted or denied it independently.
func registerProxyPoolRoutes(apiRouter *gin.RouterGroup) {
	proxyPoolRoute := apiRouter.Group("/proxy-pool")
	proxyPoolRoute.Use(middleware.AdminAuth())
	for _, route := range proxyPoolRoutes {
		proxyPoolRoute.Handle(
			route.method,
			route.path,
			middleware.RequirePermission(route.permission),
			route.handler,
		)
	}
}

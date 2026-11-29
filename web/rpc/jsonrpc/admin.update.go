package jsonrpc

import (
	"context"
	"time"

	"github.com/nuomiiiii/lite/database/auditlog"
	"github.com/nuomiiiii/lite/pkg/rpc"
	"github.com/nuomiiiii/lite/pkg/selfupdate"
)

func init() {
	RegisterWithGroupAndMeta("getSelfUpdateStatus", rpc.RoleAdmin, adminGetSelfUpdateStatus, &rpc.MethodMeta{
		Name:    "admin:getSelfUpdateStatus",
		Summary: "Return Linux self-update capability and the latest transaction result",
		Returns: "SelfUpdateCapability",
	})
	RegisterWithGroupAndMeta("startSelfUpdate", rpc.RoleAdmin, adminStartSelfUpdate, &rpc.MethodMeta{
		Name:    "admin:startSelfUpdate",
		Summary: "Download, verify and schedule an atomic Linux update",
		Params: []rpc.ParamMeta{
			{Name: "version", Type: "string", Required: true},
			{Name: "version_hash", Type: "string", Required: true},
		},
		Returns: "SelfUpdateResult",
	})
}

func adminGetSelfUpdateStatus(_ context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	capability := resolveSelfUpdateCapability()
	return capability, nil
}

func adminStartSelfUpdate(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	if err := denyAPIKey(ctx); err != nil {
		return nil, err
	}
	var params struct {
		Version     string `json:"version"`
		VersionHash string `json:"version_hash"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid update request: "+err.Error(), nil)
	}
	capability := resolveSelfUpdateCapability()
	if !capability.Supported {
		return nil, rpc.MakeError(rpc.InvalidParams, "Self update is unavailable: "+capability.Reason, capability)
	}

	updateCtx, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()
	result, err := selfupdate.PrepareAndLaunch(updateCtx, params.Version, params.VersionHash)
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to prepare update: "+err.Error(), nil)
	}
	actor, ip := auditActor(ctx)
	auditlog.Event(ip, actor, "warn", "audit.self_update", map[string]string{"version": params.Version, "hash": params.VersionHash})
	return result, nil
}

func resolveSelfUpdateCapability() selfupdate.Capability {
	return selfupdate.Capability{
		Supported: false,
		Reason:    "disabled_for_fork",
	}
}

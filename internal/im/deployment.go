package im

import (
	"errors"

	"github.com/Tencent/WeKnora/internal/product"
)

func DeploymentPlatformSupported(platform string) bool {
	switch platform {
	case "mattermost", "wecom", "feishu", "lark":
		return true
	default:
		return false
	}
}

func ValidateDeploymentChannel(channel *IMChannel) error {
	if !DeploymentPlatformSupported(channel.Platform) {
		return errors.New("Choose an available messaging platform.")
	}
	if channel.Platform == "mattermost" {
		return nil
	}

	credentials, err := ParseCredentials(channel.Credentials)
	if err != nil {
		return errors.New("Enter valid messaging credentials.")
	}
	endpoint := GetString(credentials, "api_base_url")
	if channel.Platform == "wecom" && ResolveMode(channel, "websocket") == "websocket" {
		endpoint = GetString(credentials, "ws_endpoint")
	}
	if !product.HasDeploymentEndpoint(endpoint, "weixin.qq.com", "feishu.cn", "larksuite.com") {
		return errors.New("Enter the endpoint for your internal messaging service.")
	}
	return nil
}

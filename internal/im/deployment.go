package im

import "github.com/Tencent/WeKnora/internal/product"

type DeploymentChannelError string

func (e DeploymentChannelError) Error() string { return string(e) }

const errHostedDeploymentChannel = DeploymentChannelError("Replace the hosted messaging endpoint with an internal address.")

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
		return DeploymentChannelError("Choose an available messaging platform.")
	}
	if channel.Platform == "mattermost" {
		return nil
	}

	credentials, err := ParseCredentials(channel.Credentials)
	if err != nil {
		return DeploymentChannelError("Enter valid messaging credentials.")
	}
	endpoint := GetString(credentials, "api_base_url")
	if channel.Platform == "wecom" && ResolveMode(channel, "websocket") == "websocket" {
		endpoint = GetString(credentials, "ws_endpoint")
	}
	if product.HasDeploymentEndpoint(endpoint, "weixin.qq.com", "feishu.cn", "larksuite.com") {
		return nil
	}
	if product.HasDeploymentEndpoint(endpoint) {
		return errHostedDeploymentChannel
	}
	return DeploymentChannelError("Enter the endpoint for your internal messaging service.")
}

// DeploymentChannelVisible lets administrators repair a disabled channel's connection settings.
func DeploymentChannelVisible(channel *IMChannel) bool {
	if !DeploymentPlatformSupported(channel.Platform) {
		return false
	}
	err := ValidateDeploymentChannel(channel)
	return err == nil || (!channel.Enabled && err != errHostedDeploymentChannel)
}

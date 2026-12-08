package handler

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/im"
)

func TestDeploymentPlatformsRetainInternalChannelTypes(t *testing.T) {
	for _, platform := range []string{"wecom", "feishu", "lark", "mattermost"} {
		if !im.DeploymentPlatformSupported(platform) {
			t.Errorf("internal channel platform %q is unavailable", platform)
		}
	}
	for _, platform := range []string{"slack", "telegram", "dingtalk", "wechat", "qqbot", "yunzhijia", "unknown"} {
		if im.DeploymentPlatformSupported(platform) {
			t.Errorf("platform %q is available", platform)
		}
	}
}

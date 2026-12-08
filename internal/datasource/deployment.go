package datasource

import (
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/product"
	"github.com/Tencent/WeKnora/internal/types"
)

var (
	errHostedDataSource = errors.New("Enter an internal data source endpoint.")
	errConfluenceCloud  = errors.New("Select Confluence Server or Data Center.")
)

// DeploymentConnectorAvailable mirrors the connectors registered by the application.
func DeploymentConnectorAvailable(kind string) bool {
	switch kind {
	case types.ConnectorTypeFeishu, types.ConnectorTypeFeishuDrive, types.ConnectorTypeLark, types.ConnectorTypeLarkDrive,
		types.ConnectorTypeConfluence, types.ConnectorTypeYuque, types.ConnectorTypeIMA, types.ConnectorTypeRSS,
		types.ConnectorTypeGitLab, types.ConnectorTypeSeafile, types.ConnectorTypeNextcloud:
		return true
	default:
		return false
	}
}

// ValidateDeploymentConfig keeps connectors with an internal endpoint from falling back to a hosted service.
func ValidateDeploymentConfig(kind string, cfg *types.DataSourceConfig) error {
	if _, known := ConnectorMetadataRegistry[kind]; known && !DeploymentConnectorAvailable(kind) {
		return ErrConnectorNotFound
	}
	var hostedDomains []string
	switch kind {
	case types.ConnectorTypeFeishu, types.ConnectorTypeFeishuDrive, types.ConnectorTypeLark, types.ConnectorTypeLarkDrive:
		hostedDomains = []string{"feishu.cn", "larksuite.com"}
	case types.ConnectorTypeYuque:
		hostedDomains = []string{"yuque.com"}
	case types.ConnectorTypeIMA:
		hostedDomains = []string{"ima.qq.com"}
	case types.ConnectorTypeConfluence:
		hostedDomains = []string{"atlassian.net"}
	case types.ConnectorTypeGitLab:
		// GitLab drafts can save their sync settings before credentials are added.
		if cfg != nil {
			endpoint, _ := cfg.Credentials["base_url"].(string)
			if product.HasDeploymentEndpoint(endpoint) && !product.HasDeploymentEndpoint(endpoint, "gitlab.com") {
				return errHostedDataSource
			}
		}
		return nil
	default:
		return nil
	}

	if cfg == nil {
		return ErrInvalidConfig
	}
	endpoint, _ := cfg.Credentials["base_url"].(string)
	if kind == types.ConnectorTypeConfluence {
		edition, _ := cfg.Credentials["edition"].(string)
		if strings.TrimSpace(edition) == "" {
			edition, _ = cfg.Settings["edition"].(string)
		}
		if strings.EqualFold(strings.TrimSpace(edition), "cloud") {
			return errConfluenceCloud
		}
		if strings.TrimSpace(endpoint) == "" {
			endpoint, _ = cfg.Settings["base_url"].(string)
		}
	}
	if !product.HasDeploymentEndpoint(endpoint) {
		return errors.New("Enter the endpoint for your internal data source.")
	}
	if !product.HasDeploymentEndpoint(endpoint, hostedDomains...) {
		return errHostedDataSource
	}
	return nil
}

// ValidateDeploymentSource checks a saved source before scheduling work without contacting it.
func ValidateDeploymentSource(ds *types.DataSource) error {
	cfg, err := ds.ParseConfig()
	if err != nil {
		return ErrInvalidConfig
	}
	return ValidateDeploymentConfig(ds.Type, cfg)
}

// DeploymentSourceVisible lets users reconfigure internal sources after clearing credentials.
func DeploymentSourceVisible(ds *types.DataSource) bool {
	if !DeploymentConnectorAvailable(ds.Type) {
		return false
	}
	err := ValidateDeploymentSource(ds)
	return !errors.Is(err, errHostedDataSource) && !errors.Is(err, errConfluenceCloud)
}

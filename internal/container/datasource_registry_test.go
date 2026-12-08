package container

import (
	"errors"
	"slices"
	"testing"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/types"
)

func TestConnectorRegistryExcludesPublicOnlySources(t *testing.T) {
	registry, err := initConnectorRegistry()
	if err != nil {
		t.Fatalf("initConnectorRegistry() error = %v", err)
	}
	for _, kind := range []string{types.ConnectorTypeDingTalk, types.ConnectorTypeNotion} {
		if _, err := registry.Get(kind); !errors.Is(err, datasource.ErrConnectorNotFound) {
			t.Errorf("connector %q is available: %v", kind, err)
		}
	}
	var advertised []string
	for _, connector := range datasource.ListAvailableConnectors() {
		advertised = append(advertised, connector.Type)
	}
	registered := registry.List()
	slices.Sort(advertised)
	slices.Sort(registered)
	if !slices.Equal(advertised, registered) {
		t.Errorf("advertised connector types %v differ from registered types %v", advertised, registered)
	}
}

func TestConnectorRegistryIncludesSeafile(t *testing.T) {
	registry, err := initConnectorRegistry()
	if err != nil {
		t.Fatalf("initConnectorRegistry() error = %v", err)
	}
	connector, err := registry.Get(types.ConnectorTypeSeafile)
	if err != nil {
		t.Fatalf("Seafile connector is not registered: %v", err)
	}
	if connector.Type() != types.ConnectorTypeSeafile {
		t.Fatalf("connector.Type() = %q", connector.Type())
	}
	if _, ok := connector.(datasource.FullStreamingConnector); !ok {
		t.Fatal("Seafile connector must implement datasource.FullStreamingConnector")
	}
}

func TestConnectorRegistryIncludesNextcloud(t *testing.T) {
	registry, err := initConnectorRegistry()
	if err != nil {
		t.Fatal(err)
	}
	connector, err := registry.Get(types.ConnectorTypeNextcloud)
	if err != nil {
		t.Fatalf("Nextcloud connector is not registered: %v", err)
	}
	if _, ok := connector.(datasource.FullStreamingConnector); !ok {
		t.Fatal("Nextcloud must support resumable full sync with deletion reconciliation")
	}
}

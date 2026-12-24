package clients

import (
	"testing"

	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	computev1beta1 "github.com/rossigee/provider-openstack/apis/compute/v1beta1"
	"github.com/stretchr/testify/require"
)

func TestOpenStackProviderConfigRef_FromEmbeddedSpec(t *testing.T) {
	kp := &computev1beta1.KeyPair{}
	kp.Spec.ProviderConfigReference = &xpv2.ProviderConfigReference{
		Kind: "ProviderConfig",
		Name: "openstack",
	}

	got := openStackProviderConfigRef(kp)
	require.NotNil(t, got)
	require.Equal(t, "openstack", got.Name)
	require.Equal(t, "ProviderConfig", got.Kind)
}

func TestOpenStackProviderConfigRef_NilWhenUnset(t *testing.T) {
	kp := &computev1beta1.KeyPair{}
	require.Nil(t, openStackProviderConfigRef(kp))
}

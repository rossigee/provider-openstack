package user

import (
	"context"
	"errors"
	"fmt"

	"github.com/gophercloud/gophercloud/v2"
	"github.com/gophercloud/gophercloud/v2/openstack/identity/v3/users"
	identityv1beta1 "github.com/rossigee/provider-openstack/apis/identity/v1beta1"
	"github.com/rossigee/provider-openstack/internal/clients"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/event"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"github.com/rossigee/provider-openstack/internal/features"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
)

const (
	errNotUserResource   = "managed resource is not a User"
	errTrackUsage        = "cannot track ProviderConfig usage"
	errGetProviderConfig = "cannot get ProviderConfig"
	errGetCredentials    = "cannot get credentials"
	errNewClient         = "cannot create OpenStack client"

	errGetUser    = "cannot get User"
	errCreateUser = "cannot create User"
	errUpdateUser = "cannot update User"
	errDeleteUser = "cannot delete User"
)

type External struct {
	kube     client.Client
	recorder event.Recorder
}

func (e *External) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	identityClient, err := clients.NewIdentityClient(ctx, e.kube, mg)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", errNewClient, err)
	}
	return &openstackUserClient{
		client:   identityClient,
		kube:     e.kube,
		recorder: e.recorder,
	}, nil
}

type openstackUserClient struct {
	client   *gophercloud.ServiceClient
	kube     client.Client
	recorder event.Recorder
}

func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(identityv1beta1.UserKind)
	rec := event.NewNopRecorder()

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&External{
			kube:     mgr.GetClient(),
			recorder: rec,
		}),
		managed.WithLogger(o.Logger.WithValues("controller", name)),
		managed.WithRecorder(rec),
		managed.WithPollInterval(o.PollInterval),
	}
	if o.Features.Enabled(features.EnableAlphaManagementPolicies) {
		opts = append(opts, managed.WithManagementPolicies())
	}

	r := managed.NewReconciler(mgr,
		resource.ManagedKind(identityv1beta1.SchemeGroupVersion.WithKind(identityv1beta1.UserKind)),
		opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		For(&identityv1beta1.User{}).
		Complete(r)
}

func (e *openstackUserClient) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*identityv1beta1.User)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotUserResource)
	}

	if meta.GetExternalName(cr) == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	user, err := users.Get(ctx, e.client, meta.GetExternalName(cr)).Extract()
	if gophercloud.ResponseCodeIs(err, 404) {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if err != nil {
		return managed.ExternalObservation{}, fmt.Errorf("%s: %w", errGetUser, err)
	}

	cr.Status.AtProvider = identityv1beta1.UserObservation{
		UserID:           user.ID,
		Name:             user.Name,
		Description:      user.Description,
		DomainID:         user.DomainID,
		DefaultProjectID: user.DefaultProjectID,
		Enabled:          &user.Enabled,
	}

	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: true,
	}, nil
}

func (e *openstackUserClient) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*identityv1beta1.User)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotUserResource)
	}

	password := cr.Spec.ForProvider.Password
	if cr.Spec.ForProvider.PasswordSecretRef != nil {
		ref := cr.Spec.ForProvider.PasswordSecretRef
		var secret corev1.Secret
		if err := e.kube.Get(ctx, types.NamespacedName{Namespace: cr.GetNamespace(), Name: ref.Name}, &secret); err != nil {
			return managed.ExternalCreation{}, fmt.Errorf("%s: %w", errCreateUser, err)
		}
		key := ref.Key
		if key == "" {
			key = "password"
		}
		val, ok := secret.Data[key]
		if !ok {
			return managed.ExternalCreation{}, fmt.Errorf("%s: secret %q has no key %q", errCreateUser, ref.Name, key)
		}
		password = string(val)
	}

	createOpts := users.CreateOpts{
		Name:             cr.Spec.ForProvider.Name,
		Description:      cr.Spec.ForProvider.Description,
		DomainID:         cr.Spec.ForProvider.DomainID,
		DefaultProjectID: cr.Spec.ForProvider.DefaultProjectID,
		Password:         password,
		Enabled:          cr.Spec.ForProvider.Enabled,
	}

	user, err := users.Create(ctx, e.client, createOpts).Extract()
	if err != nil {
		return managed.ExternalCreation{}, fmt.Errorf("%s: %w", errCreateUser, err)
	}

	meta.SetExternalName(cr, user.ID)

	return managed.ExternalCreation{
		ConnectionDetails: nil,
	}, nil
}

func (e *openstackUserClient) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*identityv1beta1.User)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotUserResource)
	}

	desc := cr.Spec.ForProvider.Description
	updateOpts := users.UpdateOpts{
		Name:             cr.Spec.ForProvider.Name,
		Description:      &desc,
		DefaultProjectID: cr.Spec.ForProvider.DefaultProjectID,
		Enabled:          cr.Spec.ForProvider.Enabled,
	}

	_, err := users.Update(ctx, e.client, meta.GetExternalName(cr), updateOpts).Extract()
	if err != nil {
		return managed.ExternalUpdate{}, fmt.Errorf("%s: %w", errUpdateUser, err)
	}

	return managed.ExternalUpdate{}, nil
}

func (e *openstackUserClient) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*identityv1beta1.User)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotUserResource)
	}

	result := users.Delete(ctx, e.client, meta.GetExternalName(cr))
	return managed.ExternalDelete{}, result.Err
}

func (e *openstackUserClient) Disconnect(ctx context.Context) error {
	return nil
}

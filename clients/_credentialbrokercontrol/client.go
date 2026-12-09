// AUTO-GENERATED CODE - DO NOT EDIT
// See instructions under /codegen/README.md

// Package _credentialbrokercontrol provides AWS client management functions for the credentialbrokercontrol
// AWS service.
//
// The Client() is a wrapper on credentialbrokercontrol.NewFromConfig(), which creates & caches
// the client.
//
// The Delete() clears the cached client.
package _credentialbrokercontrol

import (
	"sync"

	"github.com/TouchBistro/awesome/providers"
	"github.com/aws/aws-sdk-go-v2/service/credentialbrokercontrol"
)

var cmap sync.Map

// Client builds or returns the singleton credentialbrokercontrol client for the supplied provider
// If functional options are supplied, they are passed as-is to the underlying NewFromConfig(...)
// for the corresponding client
func Client(provider providers.CredsProvider, optFns ...func(*credentialbrokercontrol.Options)) (*credentialbrokercontrol.Client, error) {

	if provider == nil {
		return nil, providers.ErrNilProvider
	}
	if _, ok := cmap.Load(provider.Key()); !ok {
		client := credentialbrokercontrol.NewFromConfig(provider.Config(), optFns...)
		cmap.Store(provider.Key(), client)
	}
	client, _ := cmap.Load(provider.Key())
	return client.(*credentialbrokercontrol.Client), nil
}

// Must wraps the _credentialbrokercontrol.Client( ) function & panics if a non-nil error is returned.
func Must(provider providers.CredsProvider, optFns ...func(*credentialbrokercontrol.Options)) *credentialbrokercontrol.Client {

	client, err := Client(provider, optFns...)
	if err != nil {
		panic(err)
	}
	return client
}

// Delete removes the cached credentialbrokercontrol client for the supplied provider; This foreces the subsequent
// calls to Client() for the same provider to recreate & return a new instnce.
func Delete(provider providers.CredsProvider) error {

	if provider == nil {
		return providers.ErrNilProvider
	}
	if _, ok := cmap.Load(provider.Key()); ok {
		cmap.Delete(provider.Key())
	}
	return nil
}

// Refresh discards the cached credentialbrokercontrol client if it exists, builds & returns a new singleton instance
func Refresh(provider providers.CredsProvider, optFns ...func(*credentialbrokercontrol.Options)) (*credentialbrokercontrol.Client, error) {

	err := Delete(provider)
	if err != nil {
		return nil, err
	}
	return Client(provider, optFns...)
}

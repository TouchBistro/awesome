// AUTO-GENERATED CODE - DO NOT EDIT
// See instructions under /codegen/README.md

// Package _appconfigcloudextension provides AWS client management functions for the appconfigcloudextension
// AWS service.
//
// The Client() is a wrapper on appconfigcloudextension.NewFromConfig(), which creates & caches
// the client.
//
// The Delete() clears the cached client.
package _appconfigcloudextension

import (
	"sync"

	"github.com/TouchBistro/awesome/providers"
	"github.com/aws/aws-sdk-go-v2/service/appconfigcloudextension"
)

var cmap sync.Map

// Client builds or returns the singleton appconfigcloudextension client for the supplied provider
// If functional options are supplied, they are passed as-is to the underlying NewFromConfig(...)
// for the corresponding client
func Client(provider providers.CredsProvider, optFns ...func(*appconfigcloudextension.Options)) (*appconfigcloudextension.Client, error) {

	if provider == nil {
		return nil, providers.ErrNilProvider
	}
	if _, ok := cmap.Load(provider.Key()); !ok {
		client := appconfigcloudextension.NewFromConfig(provider.Config(), optFns...)
		cmap.Store(provider.Key(), client)
	}
	client, _ := cmap.Load(provider.Key())
	return client.(*appconfigcloudextension.Client), nil
}

// Must wraps the _appconfigcloudextension.Client( ) function & panics if a non-nil error is returned.
func Must(provider providers.CredsProvider, optFns ...func(*appconfigcloudextension.Options)) *appconfigcloudextension.Client {

	client, err := Client(provider, optFns...)
	if err != nil {
		panic(err)
	}
	return client
}

// Delete removes the cached appconfigcloudextension client for the supplied provider; This foreces the subsequent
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

// Refresh discards the cached appconfigcloudextension client if it exists, builds & returns a new singleton instance
func Refresh(provider providers.CredsProvider, optFns ...func(*appconfigcloudextension.Options)) (*appconfigcloudextension.Client, error) {

	err := Delete(provider)
	if err != nil {
		return nil, err
	}
	return Client(provider, optFns...)
}

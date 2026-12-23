package main

import (
	"testing"

	"github.com/lebmatter/invigil/internal/media"
	"github.com/lebmatter/invigil/models"
)

func TestMergeStorage(t *testing.T) {
	garageSaved := &models.StorageSettings{Provider: "garage", Bucket: "rec", Endpoint: "http://garage:3900",
		AccessKey: "GKsaved", SecretKey: "saved-secret", AdminEndpoint: "http://garage:3903", AdminToken: "saved-token", MaxSize: "50GiB"}

	// The config names the Garage bucket; setup fills in the saved keys.
	got := mergeStorage(media.StorageConfig{Bucket: "rec", Endpoint: "http://garage:3900", AdminEndpoint: "http://garage:3903"}, garageSaved)
	if got.AccessKey != "GKsaved" || got.SecretKey != "saved-secret" || got.AdminToken != "saved-token" || got.MaxSize != "50GiB" {
		t.Fatalf("garage: %+v", got)
	}
	// A token saved for another admin API is not used.
	got = mergeStorage(media.StorageConfig{Bucket: "rec", Endpoint: "http://garage:3900", AdminEndpoint: "http://10.0.0.9:3903"}, garageSaved)
	if got.AdminToken != "" {
		t.Fatalf("token for another admin API: %+v", got)
	}
	// Settings saved before providers existed are Garage's.
	old := *garageSaved
	old.Provider = ""
	if got := mergeStorage(media.StorageConfig{Bucket: "rec", Endpoint: "http://garage:3900"}, &old); got.SecretKey != "saved-secret" {
		t.Fatalf("older settings: %+v", got)
	}
	// The config chose nothing: the provider saved in the settings stands.
	if got := mergeStorage(media.StorageConfig{}, garageSaved); got.Kind() != "garage" || got.Bucket != "rec" || got.SecretKey != "saved-secret" {
		t.Fatalf("saved choice: %+v", got)
	}
	// The config chose the filesystem, or S3: Garage's saved keys stay out.
	for _, cfg := range []media.StorageConfig{
		{Provider: "filesystem"},
		{Provider: "s3", Bucket: "rec"},
	} {
		if got := mergeStorage(cfg, garageSaved); got.SecretKey != "" || got.Kind() != cfg.Kind() {
			t.Fatalf("%s took Garage's settings: %+v", cfg.Kind(), got)
		}
	}
	// Nothing saved.
	if got := mergeStorage(media.StorageConfig{Provider: "r2"}, nil); got.Kind() != "r2" {
		t.Fatalf("nothing saved: %+v", got)
	}
}

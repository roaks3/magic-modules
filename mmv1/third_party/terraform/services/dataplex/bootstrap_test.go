package dataplex_test

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-provider-google/google/envvar"
	"github.com/hashicorp/terraform-provider-google/google/services/dataplex"
	"github.com/hashicorp/terraform-provider-google/google/services/storage"
	transport_tpg "github.com/hashicorp/terraform-provider-google/google/transport"
)

const (
	bootstrapDataplexPartitionLocation = "us-central1"
	bootstrapDataplexPartitionLakeID   = "tf-bootstrap-dp-part-lake"
	bootstrapDataplexPartitionZoneID   = "tf-bootstrap-dp-part-zone"
	bootstrapDataplexPartitionAssetID  = "tf-bootstrap-dp-part-asset"
	bootstrapDataplexPartitionEntityID = "tf_bootstrap_partition_entity"
	bootstrapDataplexOperationWait     = 20 * time.Minute
)

var (
	bootstrapDataplexMu    sync.Mutex
	bootstrapDataplexCache = make(map[string]string)
)

func bootstrapDataplexPartitionBucketName(project string) string {
	sanitized := strings.NewReplacer(":", "-", ".", "-", "_", "-").Replace(strings.ToLower(project))
	name := "tf-bootstrap-dp-part-" + sanitized
	if len(name) > 63 {
		name = strings.TrimRight(name[:63], "-")
	}
	return name
}

// BootstrapDataplexPartitionBucket ensures a shared GCS bucket exists in the
// test project for Dataplex partition acceptance tests and returns its name.
func BootstrapDataplexPartitionBucket(t *testing.T) string {
	t.Helper()

	project := envvar.GetTestProjectFromEnv()
	bucket := bootstrapDataplexPartitionBucketName(project)
	return bootstrapDataplexOnce(t, "bucket:"+bucket, bucket, func(config *transport_tpg.Config) string {
		storageBaseURL := transport_tpg.BaseUrl(storage.Product, config)
		getURL := fmt.Sprintf("%sb/%s", storageBaseURL, bucket)
		_, err := dataplexBootstrapRequest(config, project, "GET", getURL, nil)
		if err == nil {
			return bucket
		}
		if !transport_tpg.IsGoogleApiErrorWithCode(err, 404) {
			t.Fatalf("Bootstrapping failed. Error getting GCS bucket %s: %s", bucket, err)
		}

		createURL := fmt.Sprintf("%sb?project=%s", storageBaseURL, project)
		_, err = dataplexBootstrapRequest(config, project, "POST", createURL, map[string]interface{}{
			"name":     bucket,
			"location": strings.ToUpper(bootstrapDataplexPartitionLocation),
			"iamConfiguration": map[string]interface{}{
				"uniformBucketLevelAccess": map[string]interface{}{
					"enabled": true,
				},
			},
		})
		if err != nil && !transport_tpg.IsGoogleApiErrorWithCode(err, 409) {
			t.Fatalf("Bootstrapping failed. Error creating GCS bucket %s: %s", bucket, err)
		}
		return bucket
	})
}

// BootstrapDataplexPartitionLake ensures a shared Dataplex lake exists in the
// test project and returns its lake ID.
func BootstrapDataplexPartitionLake(t *testing.T) string {
	t.Helper()

	project := envvar.GetTestProjectFromEnv()
	lake := fmt.Sprintf("projects/%s/locations/%s/lakes/%s", project, bootstrapDataplexPartitionLocation, bootstrapDataplexPartitionLakeID)
	return bootstrapDataplexOnce(t, lake, bootstrapDataplexPartitionLakeID, func(config *transport_tpg.Config) string {
		ensureDataplexBootstrapResource(t, config, project, lake, "lakeId", map[string]interface{}{
			"displayName": "Bootstrap Dataplex Partition Lake",
		})
		return bootstrapDataplexPartitionLakeID
	})
}

// BootstrapDataplexPartitionZone ensures a shared Dataplex zone exists inside
// the bootstrapped lake and returns its zone ID.
func BootstrapDataplexPartitionZone(t *testing.T) string {
	t.Helper()

	project := envvar.GetTestProjectFromEnv()
	lakeID := BootstrapDataplexPartitionLake(t)
	zone := fmt.Sprintf("projects/%s/locations/%s/lakes/%s/zones/%s", project, bootstrapDataplexPartitionLocation, lakeID, bootstrapDataplexPartitionZoneID)
	return bootstrapDataplexOnce(t, zone, bootstrapDataplexPartitionZoneID, func(config *transport_tpg.Config) string {
		ensureDataplexBootstrapResource(t, config, project, zone, "zoneId", map[string]interface{}{
			"displayName": "Bootstrap Dataplex Partition Zone",
			"type":        "RAW",
			"resourceSpec": map[string]interface{}{
				"locationType": "SINGLE_REGION",
			},
			"discoverySpec": map[string]interface{}{
				"enabled": false,
			},
		})
		return bootstrapDataplexPartitionZoneID
	})
}

// BootstrapDataplexPartitionEntity ensures a shared Dataplex asset and
// partitioned table entity exist inside the bootstrapped zone and returns the
// entity ID.
func BootstrapDataplexPartitionEntity(t *testing.T) string {
	t.Helper()

	project := envvar.GetTestProjectFromEnv()
	bucket := BootstrapDataplexPartitionBucket(t)
	lakeID := BootstrapDataplexPartitionLake(t)
	zoneID := BootstrapDataplexPartitionZone(t)

	asset := fmt.Sprintf("projects/%s/locations/%s/lakes/%s/zones/%s/assets/%s", project, bootstrapDataplexPartitionLocation, lakeID, zoneID, bootstrapDataplexPartitionAssetID)
	bootstrapDataplexOnce(t, asset, bootstrapDataplexPartitionAssetID, func(config *transport_tpg.Config) string {
		ensureDataplexBootstrapResource(t, config, project, asset, "assetId", map[string]interface{}{
			"displayName": "Bootstrap Dataplex Partition Asset",
			"resourceSpec": map[string]interface{}{
				"name": fmt.Sprintf("projects/%s/buckets/%s", project, bucket),
				"type": "STORAGE_BUCKET",
			},
			"discoverySpec": map[string]interface{}{
				"enabled": false,
			},
		})
		return bootstrapDataplexPartitionAssetID
	})

	entity := fmt.Sprintf("projects/%s/locations/%s/lakes/%s/zones/%s/entities/%s", project, bootstrapDataplexPartitionLocation, lakeID, zoneID, bootstrapDataplexPartitionEntityID)
	return bootstrapDataplexOnce(t, entity, bootstrapDataplexPartitionEntityID, func(config *transport_tpg.Config) string {
		baseURL := transport_tpg.BaseUrl(dataplex.Product, config)
		_, err := dataplexBootstrapRequest(config, project, "GET", baseURL+entity, nil)
		if err == nil {
			return bootstrapDataplexPartitionEntityID
		}
		if !transport_tpg.IsGoogleApiErrorWithCode(err, 404) {
			t.Fatalf("Bootstrapping failed. Error getting Dataplex entity %s: %s", entity, err)
		}

		collection := fmt.Sprintf("projects/%s/locations/%s/lakes/%s/zones/%s/entities", project, bootstrapDataplexPartitionLocation, lakeID, zoneID)
		_, err = dataplexBootstrapRequest(config, project, "POST", baseURL+collection, map[string]interface{}{
			"id":       bootstrapDataplexPartitionEntityID,
			"type":     "TABLE",
			"system":   "CLOUD_STORAGE",
			"asset":    bootstrapDataplexPartitionAssetID,
			"dataPath": fmt.Sprintf("gs://%s/table", bucket),
			"format": map[string]interface{}{
				"mimeType": "text/csv",
			},
			"schema": map[string]interface{}{
				"userManaged":    true,
				"partitionStyle": "HIVE_COMPATIBLE",
				"fields": []map[string]interface{}{
					{
						"name": "col1",
						"type": "STRING",
						"mode": "NULLABLE",
					},
				},
				"partitionFields": []map[string]interface{}{
					{
						"name": "country",
						"type": "STRING",
					},
					{
						"name": "state",
						"type": "STRING",
					},
				},
			},
		})
		if err != nil && !transport_tpg.IsGoogleApiErrorWithCode(err, 409) {
			t.Fatalf("Bootstrapping failed. Error creating Dataplex entity %s: %s", entity, err)
		}
		return bootstrapDataplexPartitionEntityID
	})
}

func bootstrapDataplexOnce(t *testing.T, key, replayValue string, ensure func(*transport_tpg.Config) string) string {
	t.Helper()

	if os.Getenv("VCR_MODE") == "REPLAYING" {
		return replayValue
	}
	config := transport_tpg.BootstrapConfig(t)
	if config == nil {
		return ""
	}

	bootstrapDataplexMu.Lock()
	defer bootstrapDataplexMu.Unlock()

	if value, ok := bootstrapDataplexCache[key]; ok {
		return value
	}
	value := ensure(config)
	bootstrapDataplexCache[key] = value
	return value
}

func ensureDataplexBootstrapResource(t *testing.T, config *transport_tpg.Config, project, name, idParam string, body map[string]interface{}) {
	t.Helper()

	baseURL := transport_tpg.BaseUrl(dataplex.Product, config)
	_, err := dataplexBootstrapRequest(config, project, "GET", baseURL+name, nil)
	if err == nil {
		return
	}
	if !transport_tpg.IsGoogleApiErrorWithCode(err, 404) {
		t.Fatalf("Bootstrapping failed. Error getting Dataplex resource %s: %s", name, err)
	}

	i := strings.LastIndex(name, "/")
	collection, id := name[:i], name[i+1:]
	op, err := dataplexBootstrapRequest(config, project, "POST", fmt.Sprintf("%s%s?%s=%s", baseURL, collection, idParam, id), body)
	if err != nil {
		if transport_tpg.IsGoogleApiErrorWithCode(err, 409) {
			return
		}
		t.Fatalf("Bootstrapping failed. Error creating Dataplex resource %s: %s", name, err)
	}
	if err := dataplex.DataplexOperationWaitTime(config, op, project, "Creating bootstrapped Dataplex resource "+name, config.UserAgent, bootstrapDataplexOperationWait); err != nil {
		t.Fatalf("Bootstrapping failed. Error waiting for Dataplex resource %s: %s", name, err)
	}
}

func dataplexBootstrapRequest(config *transport_tpg.Config, project, method, url string, body map[string]interface{}) (map[string]interface{}, error) {
	return transport_tpg.SendRequest(transport_tpg.SendRequestOptions{
		Config:    config,
		Method:    method,
		Project:   project,
		RawURL:    url,
		UserAgent: config.UserAgent,
		Body:      body,
		Timeout:   5 * time.Minute,
	})
}

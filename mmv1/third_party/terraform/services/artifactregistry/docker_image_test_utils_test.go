package artifactregistry_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-provider-google/google/acctest"
	"github.com/hashicorp/terraform-provider-google/google/envvar"
	"github.com/hashicorp/terraform-provider-google/google/services/artifactregistry"
	transport_tpg "github.com/hashicorp/terraform-provider-google/google/transport"
)

// testAccArtifactRegistryDockerImage pushes a minimal OCI image to the package
// packageId of the Docker repository repositoryId, and returns the image's
// version ID ("sha256:..."). Terraform can't create image versions, so this
// happens outside of Terraform: the repository is created on first use and
// deleted, along with its images, when the test finishes.
//
// The image only depends on seed, so the version ID is deterministic and VCR
// replays don't send any requests.
func testAccArtifactRegistryDockerImage(t *testing.T, location, repositoryId, packageId, seed string) string {
	t.Helper()

	imageConfig := testAccArtifactRegistryMustMarshal(t, map[string]interface{}{
		"architecture": "amd64",
		"os":           "linux",
		"config":       map[string]interface{}{"Labels": map[string]string{"seed": seed}},
		"rootfs":       map[string]interface{}{"type": "layers", "diff_ids": []string{}},
	})
	configDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(imageConfig))
	manifest := testAccArtifactRegistryMustMarshal(t, map[string]interface{}{
		"schemaVersion": 2,
		"mediaType":     "application/vnd.oci.image.manifest.v1+json",
		"config": map[string]interface{}{
			"mediaType": "application/vnd.oci.image.config.v1+json",
			"size":      len(imageConfig),
			"digest":    configDigest,
		},
		"layers": []interface{}{},
	})
	versionId := fmt.Sprintf("sha256:%x", sha256.Sum256(manifest))

	if acctest.IsVcrReplaying() {
		return versionId
	}

	config := transport_tpg.BootstrapConfig(t)
	if config == nil {
		t.Fatal("Could not bootstrap config.")
	}
	project := envvar.GetTestProjectFromEnv()
	testAccArtifactRegistryCreateDockerRepository(t, config, project, location, repositoryId)

	// Upload the image config blob, then the manifest that references it.
	imageUrl := fmt.Sprintf("https://%s-docker.pkg.dev/v2/%s/%s/%s", location, project, repositoryId, packageId)
	uploadsUrl, err := url.Parse(imageUrl + "/blobs/uploads/")
	if err != nil {
		t.Fatalf("Error parsing blob upload URL: %s", err)
	}
	res := testAccArtifactRegistryDockerRequest(t, config, "POST", uploadsUrl.String(), "", nil, http.StatusAccepted)
	uploadLocation := res.Header.Get("Location")
	if uploadLocation == "" {
		t.Fatalf("Starting a blob upload to %s returned no Location header", uploadsUrl)
	}
	uploadUrl, err := uploadsUrl.Parse(uploadLocation)
	if err != nil {
		t.Fatalf("Error parsing blob upload location %q: %s", uploadLocation, err)
	}
	if uploadUrl.RawQuery != "" {
		uploadUrl.RawQuery += "&"
	}
	uploadUrl.RawQuery += "digest=" + url.QueryEscape(configDigest)
	testAccArtifactRegistryDockerRequest(t, config, "PUT", uploadUrl.String(), "application/octet-stream", imageConfig, http.StatusCreated)
	testAccArtifactRegistryDockerRequest(t, config, "PUT", imageUrl+"/manifests/"+versionId, "application/vnd.oci.image.manifest.v1+json", manifest, http.StatusCreated)

	log.Printf("[DEBUG] Pushed Docker image %s@%s", imageUrl, versionId)
	return versionId
}

// testAccArtifactRegistryCreateDockerRepository creates a Docker repository and
// schedules its deletion at the end of the test. It does nothing if the
// repository already exists, because repository IDs are unique to each test:
// an earlier call in the same test created it and scheduled its deletion.
func testAccArtifactRegistryCreateDockerRepository(t *testing.T, config *transport_tpg.Config, project, location, repositoryId string) {
	t.Helper()

	repositoriesUrl := fmt.Sprintf("%sprojects/%s/locations/%s/repositories", testAccArtifactRegistryBaseUrl(config, location), project, location)
	res, err := transport_tpg.SendRequest(transport_tpg.SendRequestOptions{
		Config:    config,
		Method:    "POST",
		Project:   project,
		RawURL:    repositoriesUrl + "?repositoryId=" + url.QueryEscape(repositoryId),
		UserAgent: config.UserAgent,
		Body:      map[string]interface{}{"format": "DOCKER"},
	})
	if transport_tpg.IsGoogleApiErrorWithCode(err, 409) {
		return
	}
	if err != nil {
		t.Fatalf("Error creating Artifact Registry repository %q: %s", repositoryId, err)
	}
	t.Cleanup(func() {
		testAccArtifactRegistryDeleteRepository(config, project, location, repositoryId)
	})
	if err := artifactregistry.ArtifactRegistryOperationWaitTime(config, res, project, location, "Creating Repository", config.UserAgent, 5*time.Minute); err != nil {
		t.Fatalf("Error waiting to create Artifact Registry repository %q: %s", repositoryId, err)
	}
}

// testAccArtifactRegistryDeleteRepository deletes a repository and all of its
// contents. Failures are only logged: the repository sweeper removes leftover
// test repositories.
func testAccArtifactRegistryDeleteRepository(config *transport_tpg.Config, project, location, repositoryId string) {
	repositoryUrl := fmt.Sprintf("%sprojects/%s/locations/%s/repositories/%s", testAccArtifactRegistryBaseUrl(config, location), project, location, repositoryId)
	res, err := transport_tpg.SendRequest(transport_tpg.SendRequestOptions{
		Config:    config,
		Method:    "DELETE",
		Project:   project,
		RawURL:    repositoryUrl,
		UserAgent: config.UserAgent,
	})
	if err == nil {
		err = artifactregistry.ArtifactRegistryOperationWaitTime(config, res, project, location, "Deleting Repository", config.UserAgent, 5*time.Minute)
	}
	if err != nil {
		log.Printf("[ERROR] Error deleting Artifact Registry repository %q: %s", repositoryId, err)
		return
	}
	log.Printf("[DEBUG] Deleted Artifact Registry repository %q", repositoryId)
}

func testAccArtifactRegistryBaseUrl(config *transport_tpg.Config, location string) string {
	return strings.ReplaceAll(transport_tpg.BaseUrl(artifactregistry.Product, config), "{{location}}", location)
}

// testAccArtifactRegistryDockerRequest sends a request to the Docker Registry
// HTTP API, and fails the test unless the response has the wanted status.
func testAccArtifactRegistryDockerRequest(t *testing.T, config *transport_tpg.Config, method, rawUrl, contentType string, body []byte, wantStatus int) *http.Response {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, rawUrl, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("Error building request %s %s: %s", method, rawUrl, err)
	}
	req.Header.Set("User-Agent", config.UserAgent)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := config.Client.Do(req)
	if err != nil {
		t.Fatalf("Error sending request %s %s: %s", method, rawUrl, err)
	}
	defer res.Body.Close()
	resBody, _ := io.ReadAll(res.Body)
	if res.StatusCode != wantStatus {
		t.Fatalf("Request %s %s returned status %d, want %d: %s", method, rawUrl, res.StatusCode, wantStatus, resBody)
	}
	return res
}

func testAccArtifactRegistryMustMarshal(t *testing.T, v interface{}) []byte {
	t.Helper()

	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("Error marshaling %v: %s", v, err)
	}
	return b
}

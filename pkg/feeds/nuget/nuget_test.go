package nuget

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ossf/package-feeds/pkg/feeds"
	testutils "github.com/ossf/package-feeds/pkg/utils/test"
)

var testEndpoint *url.URL

func TestCanParseFeed(t *testing.T) {
	t.Parallel()
	var err error
	handlers := map[string]testutils.HTTPHandlerFunc{
		indexPath:                 indexMock,
		"/v3/catalog0/index.json": catalogMock,
		"/v3/catalog0/page1.json": catalogPageMock,
		"/v3/catalog0/data/somecatalog/new.expected.package.0.0.1.json": packageDetailMock,
	}
	srv := testutils.HTTPServerMock(handlers)
	testEndpoint, err = url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("Unexpected error during test url parsing: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}

	sut, err := New(feeds.FeedOptions{})
	if err != nil {
		t.Fatalf("Failed to create nuget feed: %v", err)
	}
	sut.baseURL = srv.URL

	cutoff := time.Now().Add(-5 * time.Minute)

	results, gotCutoff, errs := sut.Latest(cutoff)
	if len(errs) != 0 {
		t.Fatal(errs[len(errs)-1])
	}

	// Returned cutoff should match the newest package creation time of packages retrieved.
	// This time is automatically generated at approx 1 minutes ago. The threshold of 70s
	// ensures this test doesn't fail with the multiple mocked API requests.
	wantCutoff := time.Now().UTC()
	if gotCutoff.Equal(cutoff) || gotCutoff.Sub(wantCutoff).Abs() > (70*time.Second) {
		t.Errorf("Latest() cutoff %v, want %v", gotCutoff, wantCutoff)
	}

	if len(results) != 1 {
		t.Fatalf("1 result expected but %d retrieved", len(results))
	}

	const expectedName = "new.expected.package"
	const expectedVersion = "0.0.1"
	const expectedType = "nuget"
	result := results[0]

	if result.Name != expectedName {
		t.Fatalf("expected %s but %s was retrieved", expectedName, result.Name)
	}

	if result.Version != expectedVersion {
		t.Fatalf("expected version %s but %s was retrieved", expectedVersion, result.Version)
	}

	if result.Type != expectedType {
		t.Fatalf("expected type %s but %s was retrieved", expectedType, result.Type)
	}
}

func indexMock(w http.ResponseWriter, _ *http.Request) {
	var err error
	catalogEndpoint, err := makeTestURL("v3/catalog0/index.json")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	} else {
		response := fmt.Sprintf(`{"resources": [{"@id": "%s", "@type": "Catalog/3.0.0"}]}`,
			catalogEndpoint)
		_, err = w.Write([]byte(response))
		if err != nil {
			http.Error(w, testutils.UnexpectedWriteError(err), http.StatusInternalServerError)
		}
	}
}

func catalogMock(w http.ResponseWriter, _ *http.Request) {
	var err error
	pageEndpoint, err := makeTestURL("v3/catalog0/page1.json")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	} else {
		response := fmt.Sprintf(`{"items": [{"@id": "%s", "commitTimeStamp": "%s"}]}`,
			pageEndpoint, time.Now().Format(time.RFC3339))
		_, err = w.Write([]byte(response))
		if err != nil {
			http.Error(w, testutils.UnexpectedWriteError(err), http.StatusInternalServerError)
		}
	}
}

func catalogPageMock(w http.ResponseWriter, _ *http.Request) {
	var err error
	pkgAdded := "nuget:PackageDetails"
	pkgDeleted := "nuget:PackageDelete"
	pkgTemplate := `{"@id": "%s", "@type": "%s", "commitTimeStamp": "%s"}`

	addedItemURL, err := makeTestURL("v3/catalog0/data/somecatalog/new.expected.package.0.0.1.json")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	addedItem := fmt.Sprintf(pkgTemplate,
		addedItemURL,
		pkgAdded, time.Now().UTC().Format(time.RFC3339))

	oldAddedItemURL, err := makeTestURL("v3/catalog0/data/somecatalog/old.not.expected.package.0.0.1.json")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	oldAddedItem := fmt.Sprintf(pkgTemplate,
		oldAddedItemURL,
		pkgAdded, time.Now().UTC().Add(-10*time.Minute).Format(time.RFC3339))

	deletedItemURL, err := makeTestURL("v3/catalog0/data/somecatalog/modified.not.expected.0.0.1.json")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	deletedItem := fmt.Sprintf(pkgTemplate,
		deletedItemURL,
		pkgDeleted, time.Now().UTC().Format(time.RFC3339))

	response := fmt.Sprintf(`{"items": [%s, %s, %s]}`, addedItem, deletedItem, oldAddedItem)

	_, err = w.Write([]byte(response))
	if err != nil {
		http.Error(w, testutils.UnexpectedWriteError(err), http.StatusInternalServerError)
	}
}

func packageDetailMock(w http.ResponseWriter, _ *http.Request) {
	response := fmt.Sprintf(`{"id": "new.expected.package", "version": "0.0.1", "published": "%s"}`,
		time.Now().UTC().Add(-1*time.Minute).Format(time.RFC3339))

	_, err := w.Write([]byte(response))
	if err != nil {
		http.Error(w, testutils.UnexpectedWriteError(err), http.StatusInternalServerError)
	}
}

func makeTestURL(suffix string) (string, error) {
	path, err := url.Parse(suffix)
	if err != nil {
		return "", err
	}
	return testEndpoint.ResolveReference(path).String(), nil
}

func newMockedNugetFeed(t *testing.T, handlers map[string]testutils.HTTPHandlerFunc) (*Feed, func()) {
	t.Helper()
	handlers[indexPath] = indexMock
	handlers["/v3/catalog0/index.json"] = catalogMock
	srv := testutils.HTTPServerMock(handlers)
	var err error
	testEndpoint, err = url.Parse(srv.URL)
	if err != nil {
		srv.Close()
		t.Fatalf("Unexpected error during test url parsing: %v", err)
	}
	sut, err := New(feeds.FeedOptions{})
	if err != nil {
		srv.Close()
		t.Fatalf("Failed to create nuget feed: %v", err)
	}
	sut.baseURL = srv.URL
	return sut, srv.Close
}

func TestPackageDetailNotFound(t *testing.T) {
	// The catalog page lists a package whose details cannot be fetched, so nothing is polled.
	sut, closeSrv := newMockedNugetFeed(t, map[string]testutils.HTTPHandlerFunc{
		"/v3/catalog0/page1.json": catalogPageMock,
	})
	defer closeSrv()

	pkgs, _, errs := sut.Latest(time.Now().Add(-5 * time.Minute))
	if len(pkgs) != 0 {
		t.Fatalf("Latest() produced %d packages instead of none", len(pkgs))
	}
	if len(errs) != 2 {
		t.Fatalf("Latest() returned %d errors when 2 were expected: %v", len(errs), errs)
	}
	var pollErr feeds.PackagePollError
	if !errors.As(errs[0], &pollErr) {
		t.Fatalf("expected a feeds.PackagePollError, got %T: %v", errs[0], errs[0])
	}
	if !strings.HasSuffix(pollErr.Name, "new.expected.package.0.0.1.json") {
		t.Errorf("PackagePollError named %q, want the package detail URL", pollErr.Name)
	}
	if !errors.Is(errs[len(errs)-1], feeds.ErrNoPackagesPolled) {
		t.Fatalf("expected the last error to be ErrNoPackagesPolled, got: %v", errs[len(errs)-1])
	}
}

func TestPackageDetailPartialNotFound(t *testing.T) {
	// Two packages are listed but only one has details available.
	pageMock := func(w http.ResponseWriter, _ *http.Request) {
		item := `{"@id": "%s", "@type": "nuget:PackageDetails", "commitTimeStamp": "%s"}`
		now := time.Now().UTC().Format(time.RFC3339)
		okURL, _ := makeTestURL("v3/catalog0/data/somecatalog/new.expected.package.0.0.1.json")
		missingURL, _ := makeTestURL("v3/catalog0/data/somecatalog/missing.package.0.0.1.json")
		response := fmt.Sprintf(`{"items": [%s, %s]}`,
			fmt.Sprintf(item, okURL, now), fmt.Sprintf(item, missingURL, now))
		if _, err := w.Write([]byte(response)); err != nil {
			http.Error(w, testutils.UnexpectedWriteError(err), http.StatusInternalServerError)
		}
	}
	sut, closeSrv := newMockedNugetFeed(t, map[string]testutils.HTTPHandlerFunc{
		"/v3/catalog0/page1.json": pageMock,
		"/v3/catalog0/data/somecatalog/new.expected.package.0.0.1.json": packageDetailMock,
	})
	defer closeSrv()

	pkgs, _, errs := sut.Latest(time.Now().Add(-5 * time.Minute))
	if len(pkgs) != 1 {
		t.Fatalf("Latest() produced %d packages instead of the expected 1", len(pkgs))
	}
	if len(errs) != 1 {
		t.Fatalf("Latest() returned %d errors when 1 was expected: %v", len(errs), errs)
	}
	var pollErr feeds.PackagePollError
	if !errors.As(errs[0], &pollErr) {
		t.Fatalf("expected a feeds.PackagePollError, got %T: %v", errs[0], errs[0])
	}
	if !strings.HasSuffix(pollErr.Name, "missing.package.0.0.1.json") {
		t.Errorf("PackagePollError named %q, want the missing package detail URL", pollErr.Name)
	}
}

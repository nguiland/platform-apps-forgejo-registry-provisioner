package forgejo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	baseURL  string
	username string
	password string
	http     *http.Client
}

func New(baseURL, username, password string) *Client {
	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/") + apiBasePath,
		username: username,
		password: password,
		http:     &http.Client{Timeout: 20 * time.Second},
	}
}

type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Forgejo API returned HTTP %d: %s", e.StatusCode, e.Message)
}

func (c *Client) do(ctx context.Context, method, path string, body, result any) error {
	return c.doAsUser(ctx, method, path, "", body, result)
}

func (c *Client) doAsUser(ctx context.Context, method, path, username string, body, result any) error {
	_, err := c.doAsUserWithHeaders(ctx, method, path, username, body, result)
	return err
}

func (c *Client) doAsUserWithHeaders(
	ctx context.Context,
	method string,
	path string,
	username string,
	body any,
	result any,
) (http.Header, error) {
	var requestBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("Could not encode Forgejo request: %w", err)
		}
		requestBody = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, requestBody)
	if err != nil {
		return nil, fmt.Errorf("Could not create Forgejo request: %w", err)
	}
	req.SetBasicAuth(c.username, c.password)
	if username != "" {
		req.Header.Set("Sudo", username)
	}
	req.Header.Set("Accept", jsonMediaType)
	if body != nil {
		req.Header.Set("Content-Type", jsonMediaType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Forgejo request %s %s failed: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("Could not read Forgejo response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &APIError{
			StatusCode: resp.StatusCode,
			Message:    strings.TrimSpace(string(data)),
		}
	}
	if result != nil && len(data) > 0 {
		if err := json.Unmarshal(data, result); err != nil {
			return nil, fmt.Errorf("Could not decode Forgejo response: %w", err)
		}
	}
	return resp.Header, nil
}

func (c *Client) get(ctx context.Context, path string, result any) error {
	return c.do(ctx, http.MethodGet, path, nil, result)
}

func (c *Client) post(ctx context.Context, path string, body, result any) error {
	return c.do(ctx, http.MethodPost, path, body, result)
}

func (c *Client) put(ctx context.Context, path string) error {
	return c.do(ctx, http.MethodPut, path, nil, nil)
}

func (c *Client) patch(ctx context.Context, path string, body any) error {
	return c.do(ctx, http.MethodPatch, path, body, nil)
}

func (c *Client) delete(ctx context.Context, path string) error {
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

func (c *Client) getAsUserWithHeaders(ctx context.Context, path, username string, result any) (http.Header, error) {
	return c.doAsUserWithHeaders(ctx, http.MethodGet, path, username, nil, result)
}

func (c *Client) postAsUser(ctx context.Context, path, username string, body, result any) error {
	return c.doAsUser(ctx, http.MethodPost, path, username, body, result)
}

func (c *Client) deleteAsUser(ctx context.Context, path, username string) error {
	return c.doAsUser(ctx, http.MethodDelete, path, username, nil, nil)
}

func escape(value string) string { return url.PathEscape(value) }

func listAll[T any](ctx context.Context, c *Client, path, username string) ([]T, error) {
	var allItems []T
	err := forEachPage(ctx, c, path, username, func(items []T) bool {
		allItems = append(allItems, items...)
		return false
	})
	if err != nil {
		return nil, err
	}
	return allItems, nil
}

func findOne[T any](ctx context.Context, c *Client, path, username string, predicate func(T) bool) (T, bool, error) {
	var item T
	found := false
	err := forEachPage(ctx, c, path, username, func(items []T) bool {
		for _, candidate := range items {
			if predicate(candidate) {
				item = candidate
				found = true
				return true
			}
		}
		return false
	})
	return item, found, err
}

func forEachPage[T any](ctx context.Context, c *Client, path, username string, visit func([]T) bool) error {
	page := 1
	fetchedItems := 0
	for {
		pagePath, err := pathForPage(path, page)
		if err != nil {
			return fmt.Errorf("Could not build Forgejo pagination path: %w", err)
		}
		var items []T
		headers, err := c.getAsUserWithHeaders(ctx, pagePath, username, &items)
		if err != nil {
			return err
		}
		fetchedItems += len(items)
		if visit(items) {
			return nil
		}

		nextPage, hasNextPage, err := nextPageNumber(headers.Get("Link"))
		if err != nil {
			return fmt.Errorf("Could not read Forgejo pagination link: %w", err)
		}
		if hasNextPage {
			if nextPage <= page {
				return fmt.Errorf("Forgejo pagination link points to page %d after page %d", nextPage, page)
			}
			page = nextPage
			continue
		}

		totalCount := headers.Get("X-Total-Count")
		if totalCount == "" {
			return nil
		}
		total, err := strconv.Atoi(totalCount)
		if err != nil {
			return fmt.Errorf("Forgejo returned invalid X-Total-Count %q: %w", totalCount, err)
		}
		if fetchedItems >= total {
			return nil
		}
		if len(items) == 0 {
			return fmt.Errorf("Forgejo reported %d items but returned an empty page %d", total, page)
		}
		page++
	}
}

func pathForPage(path string, page int) (string, error) {
	parsedPath, err := url.Parse(path)
	if err != nil {
		return "", err
	}
	query := parsedPath.Query()
	query.Set("page", strconv.Itoa(page))
	parsedPath.RawQuery = query.Encode()
	return parsedPath.String(), nil
}

func nextPageNumber(linkHeader string) (int, bool, error) {
	for _, link := range strings.Split(linkHeader, ",") {
		if !linkHasRelation(link, "next") {
			continue
		}
		page, err := pageNumberFromLink(link)
		if err != nil {
			return 0, false, err
		}
		return page, true, nil
	}
	return 0, false, nil
}

func linkHasRelation(link, targetRelation string) bool {
	parts := strings.Split(link, ";")
	for _, parameter := range parts[1:] {
		name, value, ok := strings.Cut(strings.TrimSpace(parameter), "=")
		if ok && name == "rel" && slices.Contains(strings.Fields(strings.Trim(value, "\"")), targetRelation) {
			return true
		}
	}
	return false
}

func pageNumberFromLink(link string) (int, error) {
	linkTarget, _, _ := strings.Cut(link, ";")
	linkURL := strings.TrimSpace(strings.Trim(linkTarget, " <>"))
	parsedURL, err := url.Parse(linkURL)
	if err != nil {
		return 0, err
	}
	page, err := strconv.Atoi(parsedURL.Query().Get("page"))
	if err != nil || page < 1 {
		return 0, fmt.Errorf("next-page link %q has an invalid page number", linkURL)
	}
	return page, nil
}

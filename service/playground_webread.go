package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

const sandboxPythonWebread = `"""webread: fetch a public web page and return readable Markdown.

Usage:
    from webread import read
    print(read("https://example.com/article"))
"""
import json
import os
import urllib.parse
import urllib.request


def read(url, timeout=50.0):
    endpoint = os.environ.get("WEBREAD_ENDPOINT", "")
    if not endpoint:
        raise RuntimeError("webread is unavailable in this sandbox")
    query = urllib.parse.urlencode({"url": url})
    request = urllib.request.Request(
        endpoint + "?" + query, headers={"Accept": "application/json"}
    )
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        with opener.open(request, timeout=timeout) as response:
            payload = json.loads(response.read().decode("utf-8"))
    except Exception as exc:
        raise RuntimeError("webread failed: %s" % exc) from exc
    if not payload.get("ok"):
        raise RuntimeError(payload.get("error") or "webread failed")
    return payload.get("markdown") or ""


markdown = read


def webread(url, timeout=50.0):
    return read(url, timeout)
`

const sandboxPHPWebread = `<?php
if (!function_exists('webread')) {
    function webread($url) {
        $endpoint = getenv('WEBREAD_ENDPOINT');
        if (!$endpoint) {
            throw new RuntimeException('webread is unavailable in this sandbox');
        }
        $context = stream_context_create([
            'http' => [
                'timeout' => 50,
                'ignore_errors' => true,
                'header' => "Accept: application/json\r\n",
            ],
        ]);
        $raw = @file_get_contents($endpoint . '?url=' . rawurlencode((string)$url), false, $context);
        if ($raw === false) {
            throw new RuntimeException('webread request failed');
        }
        $data = json_decode($raw, true);
        if (!is_array($data)) {
            throw new RuntimeException('invalid webread response');
        }
        if (empty($data['ok'])) {
            throw new RuntimeException($data['error'] ?? 'webread failed');
        }
        return (string)($data['markdown'] ?? '');
    }
}
`

const sandboxRubyWebread = `require 'net/http'
require 'json'
require 'uri'

def webread(url)
  endpoint = ENV['WEBREAD_ENDPOINT'].to_s
  raise 'webread is unavailable in this sandbox' if endpoint.empty?
  uri = URI.parse(endpoint + '?url=' + URI.encode_www_form_component(url.to_s))
  http = Net::HTTP.new(uri.host, uri.port, nil, nil)
  http.open_timeout = 10
  http.read_timeout = 50
  response = http.get(uri.request_uri, { 'Accept' => 'application/json' })
  data = JSON.parse(response.body)
  raise (data['error'] || 'webread failed') unless data['ok']
  data['markdown'].to_s
end
`

const sandboxShellWebread = `#!/bin/sh
url="$1"
if [ -z "$url" ]; then
  echo "usage: webread URL" >&2
  exit 2
fi
if [ -z "$WEBREAD_ENDPOINT" ]; then
  echo "webread is unavailable in this sandbox" >&2
  exit 1
fi
curl -sS --noproxy '*' --max-time 50 -G "$WEBREAD_ENDPOINT" --data-urlencode "url=$url" | python3 -c 'import json,sys
d = json.load(sys.stdin)
print(d.get("markdown", "") if d.get("ok") else d.get("error", "webread failed"))
sys.exit(0 if d.get("ok") else 1)'
`

// ensureSandboxWebreadHelpers writes the built-in webpage reader library into
// the worker workspace so Python/JS/PHP/Ruby/Shell code can call webread(url)
// directly instead of exposing a separate model tool.
func ensureSandboxWebreadHelpers(workspaceDir string) {
	root, err := os.OpenRoot(workspaceDir)
	if err != nil {
		return
	}
	defer root.Close()
	write := func(rel, content string, mode os.FileMode) {
		if err := root.MkdirAll(filepath.Dir(rel), 0o700); err != nil {
			return
		}
		// A user may have installed their own module here. Never truncate or
		// chmod it, and never follow a guest link outside this directory handle.
		file, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return
		}
		_, _ = file.WriteString(content)
		_ = file.Close()
	}
	write(filepath.Join(".pylibs", "webread.py"), sandboxPythonWebread, 0o644)
	write(filepath.Join(".webtools", "webread.php"), sandboxPHPWebread, 0o644)
	write(filepath.Join(".webtools", "webread.rb"), sandboxRubyWebread, 0o644)
	write(filepath.Join(".webtools", "webread"), sandboxShellWebread, 0o755)
}

// sandboxReadPage reads a public page as Markdown: through the isolated broker
// inside a sandbox worker, or directly when called outside one.
func sandboxReadPage(ctx context.Context, rawURL string) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return "", os.ErrInvalid
	}
	if os.Getenv("PLAYGROUND_ISOLATED_WORKER") == "1" && playgroundBrokerRequestPipe != nil {
		return sandboxBrokerReadPage(rawURL)
	}
	result, err := ReadWebpageMarkdown(ctx, rawURL)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(result.Title) != "" && !strings.HasPrefix(strings.TrimSpace(result.Markdown), "# ") {
		return "# " + strings.TrimSpace(result.Title) + "\n\n" + result.Markdown, nil
	}
	return result.Markdown, nil
}

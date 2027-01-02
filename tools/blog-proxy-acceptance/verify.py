"""Chromium acceptance of the actual Go handler and production React component."""

import json
import sys
from urllib.parse import urlencode, urlparse, parse_qs

from playwright.sync_api import expect, sync_playwright


def main() -> None:
    site = sys.argv[1]
    screenshot = sys.argv[2] if len(sys.argv) > 2 else ""
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(headless=True)
        # This context trusts only the ephemeral test server's self-signed TLS.
        context = browser.new_context(ignore_https_errors=True)
        context.add_cookies(
            [{"name": "site_session", "value": "synthetic-site-secret", "url": site, "httpOnly": True}]
        )
        page = context.new_page()
        errors = []
        network = []
        grants = []
        page.on("pageerror", lambda error: errors.append(str(error)))
        page.on("response", lambda response: grants.append(response) if "grant=1" in response.url else None)
        page.on("response", lambda response: network.append({"status": response.status, "method": response.request.method, "path": urlparse(response.url).path, "target": parse_qs(urlparse(response.url).query).get("url", [])}))
        page.goto(site)
        author = page.frame_locator('iframe[title="Interactive example"]')
        expect(author.locator("#isolation")).to_have_text("Opaque origin isolated")
        author.locator("#request").click()
        expect(author.locator("#result")).to_have_text("Server POST succeeded")
        embed = author.frame_locator('iframe[title="Remote fixture"]')
        expect(embed.locator("#embedded")).to_have_text("Remote embed loaded with proxied fetch")
        policy = author.frame_locator('iframe[title="Policy fixture"]')
        expect(policy.locator("body")).to_contain_text("Server-mode content loaded in isolation")
        assert embed.locator("div").evaluate("element => element.getBoundingClientRect().width <= window.innerWidth + 1"), "Oversized content must fit the frame"
        embed.locator("#navigate").click()
        expect(embed.locator("#next")).to_have_text("Navigation succeeded")
        embed.locator("#submit").click()
        try:
            expect(embed.locator("#submitted")).to_have_text("Form succeeded")
        except AssertionError:
            print(json.dumps({"network": network, "page_errors": errors, "frames": [frame.locator("body").inner_text()[:500] for frame in page.frames]}))
            raise
        embed.locator("#scripted-navigation").click()
        expect(embed.locator("#scripted")).to_have_text("Script navigation succeeded")
        embed.locator("#external-navigation").click()
        expect(embed.locator("#complete")).to_have_text("External script navigation succeeded")
        assert len(grants) == 1, "The component must issue one grant without automatic replay"
        token = grants[0].json()["data"]["token"]
        user_agent = page.evaluate("navigator.userAgent")
        proxy = site + "/api/blog/proxy?" + urlencode({"cap": token, "url": "https://other.example/"})
        # Raw non-browser clients can forge Origin, but still cannot leave the
        # published block or take another reader's grant to a different UA.
        headers = {"Origin": "null", "User-Agent": user_agent}
        assert context.request.get(proxy, headers=headers).status == 403
        allowed = site + "/api/blog/proxy?" + urlencode({"cap": token, "url": "https://upstream.example/echo"})
        assert context.request.put(allowed, headers=headers).status == 403
        assert context.request.get(allowed, headers={"Origin": "null", "User-Agent": "different-reader"}).status == 403
        block = context.request.get(site + "/fixture/post").json()
        csrf = context.request.post(
            site + "/api/blog/proxy?grant=1",
            data=json.dumps({"post_id": block["id"], "origin": "https://upstream.example", "html": "invented"}),
            headers={"Origin": "https://foreign.example", "X-Blog-Reader": "1", "Content-Type": "application/json"},
        )
        assert csrf.status == 403
        assert context.request.get(site + "/api/blog/proxy?url=https://upstream.example/").status == 403
        frame = page.locator('iframe[title="Interactive example"]')
        assert frame.get_attribute("sandbox") == "allow-scripts allow-forms"
        assert frame.get_attribute("credentialless") is not None
        assert not errors, errors
        if screenshot:
            page.screenshot(path=screenshot, full_page=True)
        print(json.dumps({"checks": ["real React grant", "opaque origin", "credentialless", "POST with preflight", "nested embed fetch", "isolated server-mode document", "foreign origin denied", "CSRF denied", "no-grant denied"], "page_errors": errors}))
        context.close()
        browser.close()


if __name__ == "__main__":
    main()

#!/usr/bin/env python3
"""Application-path probes of the OpenShell upgrade qualification (CICD-UPQ-08).

Usage:
  app_probe.py anonymous <url>
      One request with no credentials and no redirects. Prints
      "status=<code> location=<host and path of the Location header>
      signin=<yes|no>" or "unreachable: <reason>". signin=yes means the
      redirect leads to sign-in: the OAuth2 Proxy's /oauth2/ path or another
      host (the identity provider), never back to the requested resource.
  app_probe.py signin <url> <expected value>
      Signs in through the service's OAuth2 Proxy and the identity provider's
      login form with UPGRADE_TEST_USER and UPGRADE_TEST_PASSWORD from the
      environment, then fetches <url>. Prints
      "status=<code> marker=<found|absent> http=<version> body=<first bytes>",
      "unreachable: <reason>" when the listener cannot be reached, or
      "signin: <reason>" when sign-in could not be completed.

Set UPGRADE_TEST_INSECURE_TLS=true to accept self-signed endpoints. Nothing
this prints contains a cookie, token or password: run.sh redacts it again.
"""
import html.parser
import http.cookiejar
import os
import ssl
import sys
import urllib.error
import urllib.parse
import urllib.request

TIMEOUT = 20


def context():
    ctx = ssl.create_default_context()
    if os.environ.get("UPGRADE_TEST_INSECURE_TLS") == "true":
        ctx.check_hostname = False
        ctx.verify_mode = ssl.CERT_NONE
    return ctx


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


class LoginForm(html.parser.HTMLParser):
    """The first form with a password field, with its action and fields."""

    def __init__(self):
        super().__init__()
        self.forms = []
        self._current = None

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if tag == "form":
            self._current = {"action": a.get("action") or "", "fields": {}, "password": False}
        elif tag == "input" and self._current is not None:
            if (a.get("type") or "").lower() == "password":
                self._current["password"] = True
            if a.get("name"):
                self._current["fields"][a["name"]] = a.get("value") or ""

    def handle_endtag(self, tag):
        if tag == "form" and self._current is not None:
            self.forms.append(self._current)
            self._current = None


def anonymous(url):
    opener = urllib.request.build_opener(urllib.request.HTTPSHandler(context=context()), NoRedirect)
    try:
        resp = opener.open(urllib.request.Request(url, method="GET"), timeout=TIMEOUT)
        code, location = resp.status, resp.headers.get("Location", "")
    except urllib.error.HTTPError as e:
        code, location = e.code, e.headers.get("Location", "")
    except (urllib.error.URLError, OSError) as e:
        print(f"unreachable: {getattr(e, 'reason', e)}")
        return 0
    target = urllib.parse.urlsplit(urllib.parse.urljoin(url, location)) if location else None
    asked = urllib.parse.urlsplit(url)
    to_signin = target is not None and (target.hostname != asked.hostname or target.path.startswith("/oauth2/"))
    where = f"{target.hostname}{target.path}" if target is not None else "-"
    print(f"status={code} location={where} signin={'yes' if to_signin else 'no'}")
    return 0


def signin(url, expected):
    user, password = os.environ.get("UPGRADE_TEST_USER", ""), os.environ.get("UPGRADE_TEST_PASSWORD", "")
    if not user or not password:
        print("signin: UPGRADE_TEST_USER and UPGRADE_TEST_PASSWORD are needed to sign in through the login form")
        return 0
    jar = http.cookiejar.CookieJar()
    opener = urllib.request.build_opener(urllib.request.HTTPSHandler(context=context()),
                                         urllib.request.HTTPCookieProcessor(jar))
    try:
        resp = opener.open(url, timeout=TIMEOUT)
    except urllib.error.HTTPError as e:
        print(f"status={e.code} marker=absent http=- body=-")
        return 0
    except (urllib.error.URLError, OSError) as e:
        print(f"unreachable: {getattr(e, 'reason', e)}")
        return 0
    body = resp.read(65536).decode("utf-8", "replace")
    form = next((f for f in _forms(body) if f["password"]), None)
    if form is not None:
        fields = dict(form["fields"])
        fields.update({"username": user, "password": password})
        action = urllib.parse.urljoin(resp.geturl(), form["action"])
        try:
            resp = opener.open(urllib.request.Request(action, data=urllib.parse.urlencode(fields).encode(),
                                                      method="POST"), timeout=TIMEOUT)
        except urllib.error.HTTPError as e:
            print(f"signin: the login form answered {e.code}")
            return 0
        except (urllib.error.URLError, OSError) as e:
            print(f"signin: cannot submit the login form: {getattr(e, 'reason', e)}")
            return 0
        if urllib.parse.urlsplit(resp.geturl()).hostname != urllib.parse.urlsplit(url).hostname:
            print(f"signin: sign-in ended on {urllib.parse.urlsplit(resp.geturl()).hostname}, not the service host")
            return 0
        body = resp.read(65536).decode("utf-8", "replace")
    elif urllib.parse.urlsplit(resp.geturl()).hostname != urllib.parse.urlsplit(url).hostname:
        print(f"signin: no login form at {urllib.parse.urlsplit(resp.geturl()).hostname}")
        return 0
    version = {10: "HTTP/1.0", 11: "HTTP/1.1"}.get(getattr(resp, "version", 0), "-")
    found = "found" if expected in body else "absent"
    snippet = " ".join(body[:80].split())
    print(f"status={resp.status} marker={found} http={version} body={snippet or '-'}")
    return 0


def _forms(body):
    p = LoginForm()
    p.feed(body)
    return p.forms


def main(argv):
    if len(argv) == 3 and argv[1] == "anonymous":
        return anonymous(argv[2])
    if len(argv) == 4 and argv[1] == "signin":
        return signin(argv[2], argv[3])
    print(__doc__, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))

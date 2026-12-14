"""Complete a local Dex authorization grant inside the disposable PVE VM."""

import http.cookiejar
import json
import pathlib
import sys
import urllib.error
import urllib.parse
import urllib.request


class LocalRedirect(urllib.request.HTTPRedirectHandler):
    """Do not send the grant outside the private issuer."""

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        check_origin(newurl)
        if urllib.parse.urlsplit(newurl).path == '/callback':
            return None
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def check_origin(url: str) -> None:
    parsed = urllib.parse.urlsplit(url)
    if parsed.scheme != 'https' or parsed.netloc != 'localhost:8542':
        raise ValueError('unexpected issuer')


def main() -> None:
    url = sys.stdin.read()
    check_origin(url)
    client = urllib.request.build_opener(
        LocalRedirect(), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar())
    )
    with client.open(url, timeout=10) as page:
        login = page.url
    check_origin(login)
    password = pathlib.Path('/run/identity/login').read_text().strip()
    data = urllib.parse.urlencode(
        {'login': 'login@lab.invalid', 'password': password}
    )
    try:
        with client.open(login, data.encode(), timeout=10):
            raise ValueError('issuer did not redirect')
    except urllib.error.HTTPError as response:
        location = response.headers['Location']
        check_origin(location)
        callback = urllib.parse.urlsplit(location)
        if callback.path != '/callback' or response.code not in (302, 303):
            raise ValueError('unexpected callback') from None
        params = urllib.parse.parse_qs(callback.query)
        json.dump({k: params[k][0] for k in ('code', 'state')}, sys.stdout)


if __name__ == '__main__':
    main()

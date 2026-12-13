"""Publish the signed release APK on GitHub Releases and announce it.

Run after `gradlew assembleRelease` (bump versionCode/versionName in
app/build.gradle.kts first). It:
  - uploads the APK to a GitHub release "app-v<versionName>" (free hosting with
    no bandwidth limit, so app downloads don't use the server's bandwidth)
  - writes backend/static/download/android.json (the app's update check, the
    site's "Get the app", and where /download/android redirects)
Uses your saved git login for github.com (the same one `git push` uses).

Usage: python publish.py "What's new in this version"
       python publish.py --apk path/to/app.apk --version 1.4.2 --code 8 "notes"
"""
import argparse, json, os, subprocess, urllib.error, urllib.parse, urllib.request

REPO = 'OkaforDavis/BETELITE'
ASSET = 'CrestArena.apk'
here = os.path.dirname(os.path.abspath(__file__))


def token():
    out = subprocess.run(['git', 'credential', 'fill'], input='protocol=https\nhost=github.com\n\n',
                         capture_output=True, text=True, check=True).stdout
    for line in out.splitlines():
        if line.startswith('password='):
            return line[len('password='):]
    raise SystemExit('No saved GitHub login found for git')


def gh(method, url, tok, body=None, data=None, ctype='application/json'):
    headers = {'Authorization': 'token ' + tok, 'Accept': 'application/vnd.github+json', 'User-Agent': 'crestarena-publish'}
    if body is not None:
        data = json.dumps(body).encode()
    if data is not None:
        headers['Content-Type'] = ctype
    req = urllib.request.Request(url, data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(req) as r:
            raw = r.read()
            return r.status, (json.loads(raw) if raw else {})
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read() or b'{}')


def upload(apk, version, notes):
    tok = token()
    tag = 'app-v' + version
    api = 'https://api.github.com/repos/' + REPO
    code, rel = gh('GET', f'{api}/releases/tags/{tag}', tok)
    if code == 404:
        code, rel = gh('POST', f'{api}/releases', tok, {'tag_name': tag, 'name': 'CrestArena ' + version, 'body': notes})
        if code >= 300:
            raise SystemExit(f'Could not create the release: {code} {rel}')
    for a in rel.get('assets', []):
        if a['name'] == ASSET:  # re-publishing the same version: replace the file
            gh('DELETE', f"{api}/releases/assets/{a['id']}", tok)
    up = rel['upload_url'].split('{')[0] + '?' + urllib.parse.urlencode({'name': ASSET})
    # curl handles the 13 MB upload reliably (Python's urllib drops it).
    r = subprocess.run(['curl', '-s', '-X', 'POST', '-H', 'Authorization: token ' + tok,
                        '-H', 'Content-Type: application/vnd.android.package-archive', '--data-binary', '@' + apk, up],
                       capture_output=True, text=True)
    asset = json.loads(r.stdout or '{}')
    if 'browser_download_url' not in asset:
        raise SystemExit(f'Upload failed: {r.stdout[:300]} {r.stderr[:300]}')
    return asset['browser_download_url']


def main():
    p = argparse.ArgumentParser()
    p.add_argument('notes', nargs='?', default='A new version of the app is ready.')
    p.add_argument('--apk'); p.add_argument('--version'); p.add_argument('--code', type=int)
    a = p.parse_args()
    if a.apk:
        apk, version, code = a.apk, a.version, a.code
    else:
        out = os.path.join(here, 'app', 'build', 'outputs', 'apk', 'release')
        meta = json.load(open(os.path.join(out, 'output-metadata.json')))['elements'][0]
        apk, version, code = os.path.join(out, meta['outputFile']), meta['versionName'], meta['versionCode']
    url = upload(apk, version, a.notes)
    info = {
        'versionCode': code,
        'versionName': version,
        'sizeMB': round(os.path.getsize(apk) / 1e6, 1),
        'notes': a.notes,
        'url': url,
    }
    dest = os.path.join(here, '..', 'backend', 'static', 'download', 'android.json')
    json.dump(info, open(dest, 'w'), indent=2)
    print('Published', info)


if __name__ == '__main__':
    main()

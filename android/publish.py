"""Copy the signed release APK to the website and announce it.

Run after `gradlew assembleRelease` (bump versionCode/versionName in
app/build.gradle.kts first). Writes:
  backend/static/download/crestarena.apk   (served at /download/android)
  backend/static/download/android.json     (the app's update check + the site's "Get the app")
Usage: python publish.py "What's new in this version"
"""
import json, os, shutil, sys

here = os.path.dirname(os.path.abspath(__file__))
out = os.path.join(here, 'app', 'build', 'outputs', 'apk', 'release')
meta = json.load(open(os.path.join(out, 'output-metadata.json')))['elements'][0]
apk = os.path.join(out, meta['outputFile'])
dest = os.path.join(here, '..', 'backend', 'static', 'download')
os.makedirs(dest, exist_ok=True)
shutil.copyfile(apk, os.path.join(dest, 'crestarena.apk'))
info = {
    'versionCode': meta['versionCode'],
    'versionName': meta['versionName'],
    'sizeMB': round(os.path.getsize(apk) / 1e6, 1),
    'notes': sys.argv[1] if len(sys.argv) > 1 else 'A new version of the app is ready.',
}
json.dump(info, open(os.path.join(dest, 'android.json'), 'w'), indent=2)
print('Published', info)

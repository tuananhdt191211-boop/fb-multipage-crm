#!/bin/sh
set -eu
cd "$(dirname "$0")"
target=../web-vue/public/PagePilot-Facebook.zip
rm -f "$target"
zip -X "$target" manifest.json bridge.js links.mjs popup.html popup.css popup.js worker.js post.mjs planner.html planner.js planner.css schedule.mjs panel.html panel.js panel.css local.html local.js thread.mjs history.mjs diagnose.html diagnose.js diagnostic.mjs

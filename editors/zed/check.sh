#!/bin/sh
# Checks the Zed extension against its grammars: every query compiles, the Go
# part of the two highlights files agrees, the snippets are the VS Code
# extension's, and the grammars' sources at the revision extension.toml names
# are the working tree's. Run from the repository root after npm ci in
# grammars/tree-sitter-vuka.
set -eu

zed=editors/zed
grammars=grammars/tree-sitter-vuka
root=$PWD
ts="$root/$grammars/node_modules/.bin/tree-sitter"
err=$(mktemp)
status=0

check() { # grammar dir, language dir, sample file
	for q in "$zed/languages/$2"/*.scm; do
		if ! (cd "$grammars/$1" && "$ts" query "$root/$q" "$root/$3" >/dev/null 2>"$err"); then
			echo "$q:"
			grep -v -e 'parser directories' -e 'init-config' -e 'configuration file' -e 'language grammars' "$err"
			status=1
		fi
	done
}
check vuka vuka transpile/testdata/golden/jsx_components.vuka
check vuka_html vuka-html editors/vscode/test/fixtures-html/sales.vuka.html

# An embed page's script is imports alone, with no package clause: its markup
# parses as vuka-html, the injection hands its raw text to the vuka grammar,
# which parses it clean (no ERROR or MISSING) and highlights the imports.
embed=editors/vscode/test/fixtures-html/embed-imports.vuka.html
body=$(mktemp).vuka
sed -n '/<script lang="go">/,/<\/script>/p' "$embed" | sed '1d;$d' >"$body"
for g in vuka_html:"$root/$embed" vuka:"$body"; do
	out=$(cd "$grammars/${g%%:*}" && "$ts" parse "${g#*:}" 2>/dev/null) || true
	if [ -z "$out" ] || printf '%s\n' "$out" | grep -qE 'ERROR|MISSING'; then
		echo "$embed: ${g#*:} does not parse as ${g%%:*}"
		status=1
	fi
done
printf '%s\n' "$(cd "$grammars/vuka" && "$ts" query "$root/$zed/languages/vuka/highlights.scm" "$body" 2>/dev/null)" | grep -q 'keyword.*`import`' || { echo "$embed: the script's import isn't highlighted"; status=1; }
grep -q '#set! injection.language "vuka"' "$zed/languages/vuka-html/injections.scm" || { echo "languages/vuka-html/injections.scm: <script lang=\"go\"> isn't injected as vuka"; status=1; }
rm -f "$body" "${body%.vuka}"

go_part() { sed '/^; Markup/,$d' "$1"; }
if [ "$(go_part "$zed/languages/vuka/highlights.scm")" != "$(go_part "$zed/languages/vuka-html/highlights.scm")" ]; then
	echo "the Go part of languages/vuka-html/highlights.scm differs from languages/vuka/highlights.scm"
	status=1
fi

cmp -s editors/vscode/snippets/vuka.json "$zed/snippets/vuka.json" || { echo "snippets/vuka.json differs from the VS Code extension's"; status=1; }
cmp -s editors/vscode/snippets/vuka-html.json "$zed/snippets/vuka html.json" || { echo "snippets/vuka html.json differs from the VS Code extension's vuka-html.json"; status=1; }

for rev in $(sed -n 's/^rev = "\(.*\)"/\1/p' "$zed/extension.toml" | sort -u); do
	if ! git diff --quiet "$rev" -- "$grammars/common" "$grammars/vuka/src" "$grammars/vuka_html/src"; then
		echo "extension.toml's grammar rev $rev doesn't hold the grammars as they are: commit them and set rev to that commit"
		status=1
	fi
done

# Both languages are the server's on their files alone (a host app's embed
# pages too: no vuka-app gate), and a save formats through it: no language
# config names another formatter or code actions of its own.
for lang in "Vuka" "Vuka HTML"; do
	grep -q "^languages = .*\"$lang\"" "$zed/extension.toml" || { echo "extension.toml: the language server doesn't serve $lang"; status=1; }
done
for c in "$zed/languages"/*/config.toml; do
	if grep -qE '^(formatter|code_actions_on_format|language_servers)\b' "$c"; then
		echo "$c: a save formats through vuka lsp; name no other formatter or server"
		status=1
	fi
done
grep -q 'path_suffixes = \["vuka.html"\]' "$zed/languages/vuka-html/config.toml" || { echo "languages/vuka-html: .vuka.html isn't its suffix"; status=1; }
exit $status

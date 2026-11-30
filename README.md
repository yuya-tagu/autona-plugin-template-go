# autona-plugin-template-go

A template for an [Autona](https://github.com/yuya-tagu/Autona) plugin written in Go. Standard library only; shipped as a single exe.
Autona のプラグインを Go で書くための雛形です。標準ライブラリだけで動き、単一の exe で配ります。

> **Do not publish with the id `example.hello`.** It is a placeholder: change `id` (and the names around it) before your first release, or Autona will treat your plugin as the sample.
> **`example.hello` のまま公開しないでください。** 雛形の仮の id です。最初のリリースの前に必ず自分の id に変えてください。

Requirements: Go 1.22 or later, Python 3.12 and `pip install pytest` (Python runs `build.py` and the packaging tests).
前提: Go 1.22 以上・Python 3.12・`pip install pytest`（`build.py` とパッケージングのテストを Python で走らせます）。

The sample job `hello` takes a name, reports stage / progress / log, honours the cancel and writes a text artifact. The plugin id `example.hello` is a placeholder. `protocol.go` is a small Worker Protocol 1 helper (describe, request.json, events, cancel, exit codes); `main.go` is the job.

## English

1. **Use this template** on GitHub to make your own repository. Change `module` in `go.mod`.
2. Replace the names:
   - `plugin.json`: `id` (`<author>.<name>`, lowercase; `taguyan.` is reserved), `name`, `author`, `description`, `permissions` (declare what you really use), `jobs`, and `update.github` (the placeholder `"you/your-repo"` becomes your own repository, so Autona can look for updates). `entry` is `["bin/hello.exe"]`: rename it together with `EXE_NAME` in `build.py`.
   - `main.go`: your job handlers and the `jobs` map (keys = job ids in `plugin.json`).
   - `LICENSE`: add your own copyright line and keep the `taguyan` line (the template's). Optionally add `icon.png` (png, up to 256 KiB, `"icon": "icon.png"` in `plugin.json`).
3. **Try it as a development folder.** Autona runs `entry` as a file of the plugin folder (a command such as `go run .` does not work: the job's working directory is the job folder). So build first, and again after every change:
   ```
   python build.py --dev
   ```
   Then, in Autona, turn on the developer option in the Plugins page and add this folder.
4. **Fake host** (no Autona needed), after `python build.py --dev`:
   ```
   python autona_plugin.py check --dev .
   python autona_plugin.py run . hello
   ```
   `run` is `python autona_plugin.py run . hello [--params p.json] [--setting K=V] [--input K=PATH] [--cancel-after N]`. `go test ./...` tests the protocol helper; `python -m pytest` tests the packaging and, when `bin/hello.exe` exists, the exe through the fake host.
5. **Release.** Set `version` in `plugin.json`, commit, then push a tag `v<version>` (e.g. `git tag v0.1.0 && git push origin v0.1.0`). The workflow builds the exe, runs `check` on the staged folder, and publishes a release with the zip and `autona-plugin.json`. Locally: `python build.py --check`.
6. **Listing.** To get listed in Autona's plugin page, follow [docs/plugins/README.md](https://github.com/yuya-tagu/Autona/blob/main/docs/plugins/README.md) (the release must have `autona-plugin.json` and the zip, and the repository a LICENSE).

Rules to keep: events are one JSON object per stdout line, UTF-8; stdin stays open and a `cancel` line (or EOF) means stop; exit 0 done, 2 a failure the user can fix (with an `error` event), 130 cancelled; the zip holds one `<id>/` folder with `/` separators and ASCII names (`build.py` does this); do not put secrets in events or logs.

## 日本語

1. GitHub の **Use this template** で自分のリポジトリを作り、`go.mod` の `module` を変えます。
2. 名前を置き換えます。
   - `plugin.json`: `id`（`作者.名前`・小文字。`taguyan.` は予約）・`name`・`author`・`description`・`permissions`（実際に使う物だけ）・`jobs`・`update.github`（仮の `"you/your-repo"` を自分のリポジトリに置き換えます。更新の確認に使います）。`entry` は `["bin/hello.exe"]`。変えるときは `build.py` の `EXE_NAME` と揃えます。
   - `main.go`: ジョブの処理と `jobs`（キーは `plugin.json` のジョブ id）。
   - `LICENSE`: 自分の著作権の行を足し、雛形の `taguyan` の行は残します。`icon.png` は任意（png・256 KiB まで・`plugin.json` に `"icon": "icon.png"`）。
3. **開発中のフォルダとして試す**: Autona は `entry` をプラグインフォルダの中のファイルとして起動します（`go run .` のようなコマンドは、ジョブの作業フォルダが違うので使えません）。なので最初と、変更のたびに次を実行します。
   ```
   python build.py --dev
   ```
   そのあと Autona のプラグインのページで開発者向けの設定を有効にし、このフォルダを追加します。
4. **偽ホスト**（Autona 無しで確かめる。先に `python build.py --dev`）: `python autona_plugin.py check --dev .` と `python autona_plugin.py run . hello`。`go test ./...` はプロトコルのヘルパー、`python -m pytest` はパッケージングと（`bin/hello.exe` があれば）偽ホスト経由の exe をテストします。
5. **リリース**: `plugin.json` の `version` を決めてコミットし、タグ `v<version>` を push します。CI が exe を作り、`check` を通し、zip と `autona-plugin.json` を付けたリリースを作ります。手元では `python build.py --check`。
6. **掲載の申請**: [docs/plugins/README.md](https://github.com/yuya-tagu/Autona/blob/main/docs/plugins/README.md) に従います（リリースに `autona-plugin.json` と zip、リポジトリに LICENSE が必要）。

守ること: イベントは stdout に 1 行 1 JSON（UTF-8）。stdin は開いたままで `cancel` の行（か EOF）で止まる。終了コードは 0 成功・2 利用者が直せる失敗（`error` イベント付き）・130 中止。zip は `<id>/` 1 フォルダ・`/` 区切り・ASCII 名（`build.py` が作ります）。イベントやログに秘密を出さない。

## License

MIT. `autona_plugin.py` is Autona's official SDK (MIT), copied here unchanged.

# cucumber-ansible

cucumber-js のステップから `ansible-playbook` を呼んでシナリオを流すための道具のイメージ。シナリオを 1 つずつ別のプロセス（Kubernetes なら別の Pod）で流すための一覧も出せる。リポジトリの静的な確かめ（Go のテスト、kustomize build、ansible-lint）に使う道具も入れている。

| 入っているもの | 版 | 固定のしかた |
| --- | --- | --- |
| Debian trixie と Node.js 24 | 公式の `node:24-trixie-slim`（Node.js 24.24.0） | Dockerfile の digest（amd64 と arm64 を含む索引）。版は tool-versions.env にも書き、違えばイメージを作るときに止まる |
| cucumber-js（`@cucumber/cucumber`） | 13.3.0 | package.json・package-lock.json |
| Python 3 と Ansible（`ansible`） | 15.1.0（ansible-core 2.22.1） | requirements.txt |
| ansible-lint | 26.11.1 | requirements.txt |
| Go | 1.27.1（公式の `golang:1.27.1-trixie` から写す） | Dockerfile の digest。`GOTOOLCHAIN=local` なので、使う側の go.mod がより新しい Go を求めると止まる |
| kustomize | 5.8.3 | tool-versions.env（公式の配布物の SHA-256 を照合して入れる） |
| ssh・git・curl | Debian のパッケージ | 固定していない（イメージを作ったときの Debian trixie の版） |

ユーザーは `node`（root ではない）。

## 使い方

コンテナの中で、cucumber-js のプロジェクト（`package.json` がある場所）に移ってから使う。

```bash
# すべてのシナリオを流す（引数は cucumber-js に渡る）
run-cucumber
# 1 つのシナリオだけ流す
run-cucumber features/example.feature:7
# シナリオ（Examples の行ごと）の一覧を「ファイル:行」の JSON の配列で出す（引数は cucumber-js に渡る）
list-scenarios --tags 'not @destructive'
```

- プロジェクトの `package.json` の `@cucumber/cucumber` は、イメージと同じ版（13.3.0）に固定する。違うと `run-cucumber` は流さずに止まる。
- ステップの定義が `import` する `@cucumber/cucumber` と、それを流す cucumber-js を同じものにするため、`run-cucumber` はイメージの `node_modules` をプロジェクトの `node_modules` としてつなぐ。プロジェクトにすでに `node_modules` のディレクトリがあると止まる。
- cucumber-js の設定ファイルに `paths` を書くと、`ファイル:行` を渡しても設定の分が足されるので、1 つずつ流すときは `paths` を書かない（既定の `features/` を使う）。
- Ansible は、誰でも書けるディレクトリにある `ansible.cfg` を読まない。プロジェクトはこのイメージのユーザー（`node`）で取り出す。

## イメージを使えない場所で同じ版を入れる

コンテナを動かせない作業環境などでは、`install-tools.sh` が、このイメージと同じ版（tool-versions.env と requirements.txt）を指定した場所に入れる。イメージを作るときも同じスクリプトを使う。PATH・シェルの設定・ほかの場所の道具には触らない。macOS 標準の bash 3.2 でも動く。

```bash
# Node.js・kustomize・Ansible と ansible-lint を ~/.local/share/cucumber-ansible に入れ、その bin を PATH の先頭に足して使う
cucumber-ansible/install-tools.sh ~/.local/share/cucumber-ansible node kustomize python
```

- 取ってきたファイルは tool-versions.env の SHA-256 と照合してから展開し、合わなければ何も入れずに止まる。
- 最後に、入れた道具がその機械で動いて決めた版を名乗るかを確かめる。動かない・版が違えば 1 で終わる。
- Go は入れない。手元では、使う側の go.mod の `toolchain` が版を決める（go の命令が自分で取る）。
- 版を上げるときは、tool-versions.env の版と SHA-256 を一緒に変える（Node.js は Dockerfile の基のイメージの digest も）。

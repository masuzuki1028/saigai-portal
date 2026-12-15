# saigai-timeline

登録した地点の周辺で起きている災害情報（公式情報 + SNS の現場の声）を、1本のタイムラインにまとめて表示するサービス。
詳細な設計は `docs/` にある。設計判断に迷ったら、まず該当するドキュメントを確認すること。

## 技術スタック

> 依存パッケージは公開から2週間以上経ったバージョンに固定する（セキュリティ修正は例外）。

| 領域 | 採用技術 | バージョン |
| --- | --- | --- |
| フロントエンド | Next.js（App Router, `output: 'export'` の静的出力）+ React + TypeScript | Next.js 16.4.2（セキュリティ修正のため2週間の例外）/ React 19.3.0 / TypeScript 5.9.3 |
| 地図 | MapLibre GL JS + 国土地理院タイル | 6.12.0 |
| Node.js | `web/.nvmrc` で固定、パッケージ管理は npm | 24.21.0 |
| バックエンド | Go（AWS Lambda, `provided.al2023`, arm64）。`cmd/<関数名>/` が Lambda ごとの main、部品の組み立ては `internal/awsenv` | 1.26（toolchain 1.26.12（セキュリティ修正のため2週間の例外）、`api/go.mod`）/ aws-lambda-go 1.55.1 |
| API | API Gateway HTTP API + JWT オーソライザ | - |
| データ | DynamoDB（オンデマンド）、S3 | - |
| 非同期処理 | SQS（+ DLQ）、EventBridge Scheduler | - |
| 認証 | Amazon Cognito（Authorization Code + PKCE、MFA / パスキー） | - |
| 配信 | S3 + CloudFront（OAC）+ WAF | - |
| 暗号化・秘密情報 | KMS（エンベロープ暗号化）、SSM Parameter Store（SecureString） | - |
| 通知 | SES、Web Push、Slack / Teams Webhook | - |
| IaC | Terraform（state は S3 に保存し、`use_lockfile` でロック） | 1.16.5（`infra/.terraform-version`）/ AWS provider 6.67.0 |
| CI/CD | GitHub Actions（AWS へは OIDC で認証） | - |
| リージョン | ap-northeast-1（CloudFront 用の証明書のみ us-east-1） | - |
| API 仕様 | OpenAPI（`api/openapi.yaml`）。Go は oapi-codegen、TS は openapi-typescript + openapi-fetch で生成 | oapi-codegen 2.7.2 / openapi-typescript 7.13.0 / openapi-fetch 0.17.0 |

## テスト・動作検証

詳細は docs/08_test_strategy.md を参照。

| 層 | ツール |
| --- | --- |
| web: ユニット / コンポーネント | Vitest + React Testing Library（jsdom。MapLibre はモックに差し替える） |
| web: API モック | MSW（`web/src/mocks/`。シナリオ単位の fixture を用意し、Vitest・開発サーバー・E2E で共通利用） |
| web: E2E | Playwright（スマホのビューポート優先、Chromium + WebKit）、`@axe-core/playwright` |
| api: ユニット | `go test`（テーブル駆動）、`go-cmp`、Go 標準のファジング、`httptest.Server` で外部 API を代替 |
| api: 結合 | DynamoDB Local（`compose.yaml`）。ビルドタグ `integration` |
| api: 仕様との整合 | `kin-openapi` でレスポンスを OpenAPI スキーマと照合する |
| ローカル確認 | `api/cmd/local`（net/http で API を起動）、`api/cmd/replay`（電文 XML を流して災害時の流れを再現）、Mailpit |
| 負荷 | k6（Phase 2 以降） |

テストを書くときのルール:

- API を変更するときは、先に `api/openapi.yaml` を変更してから型を再生成する。生成したコードはコミットする
- CI から外部サービス（気象庁・P2P地震情報・国土地理院・SNS・地図タイル）を呼ばない。`testdata/` の fixture を使う
- 新しいエンドポイントを追加したら、認可テスト（他人のデータにアクセスできないこと）を必ず追加する
- ローカル専用の認証バイパスはビルドタグ `local` の中にだけ置く。Lambda のビルドに含めない
- フロントのテストは見える振る舞い（`getByRole` など）で書き、実装の詳細に依存しない

## 静的解析・脆弱性検査

| 種類 | 対象 | ツール | 実行タイミング |
| --- | --- | --- | --- |
| Lint / SAST | Go | `go vet`、`golangci-lint`（`gosec` を含む） | PR |
| Lint / SAST | TypeScript | ESLint（セキュリティ系ルールを含む）、`tsc --noEmit` | PR |
| SAST | 全体 | CodeQL（公開リポジトリの場合。非公開なら Semgrep OSS で代替） | PR |
| SCA（依存ライブラリ） | Go | `govulncheck` | PR / 週次 |
| SCA | npm | `npm audit`、`actions/dependency-review-action` | PR / 週次 |
| IaC | Terraform | `terraform fmt` / `validate`、`tflint`、`trivy config` | PR |
| 秘密情報 | 全体 | `gitleaks`（pre-commit と CI の両方） | コミット時 / PR |
| DAST | 本番（パッシブ） | OWASP ZAP ベースラインスキャン | 週次 |
| 依存の自動更新 | Go / npm / GitHub Actions / Terraform provider | Dependabot（Renovate への切り替えを検討中） | 週次 |

## リポジトリ構成（モノレポ）

```
web/           # Next.js
  src/mocks/   # MSW ハンドラと fixture
  e2e/         # Playwright
api/           # Go。cmd/<関数名>/ に Lambda ごとの main、internal/ にドメインロジック
  openapi.yaml # API 仕様（フロントとバックエンドの共通の正）
  cmd/local/   # ローカル API サーバー
  cmd/replay/  # 災害シナリオの再現
  cmd/opsctl/  # リリース・ロールバック・DR 切り替えの CLI
infra/         # Terraform。bootstrap/ に state・OIDC・ロール、modules/ に再利用モジュール、envs/prod/ に本番の設定（東京・大阪の両リージョン）。AWS は個人のアカウント1つに prod だけ
docs/          # 設計ドキュメント
compose.yaml   # DynamoDB Local / Mailpit
.github/       # workflows / dependabot.yml / CODEOWNERS
```

## 守るべき制約

- **常時起動のリソースを使わない**: EC2 / ECS / RDS / NAT Gateway は使わない。Lambda は VPC の外で動かす。低コストを優先する
- **長期のアクセスキーを作らない**: CI は OIDC。人は MFA 必須の IAM ユーザー（アクセスキーなし）でログインし、`aws login` とロールの引き受けで一時クレデンシャルを使う（Identity Center は使わない）
- **最小権限**: Lambda には関数ごとに専用の IAM ロールを付ける。KMS の `Decrypt` 権限は `api` と `notifier` だけに与える
- **認可**: リクエストに含まれる `orgId` / `ownerId` は信用しない。必ずトークンの `sub` から `userId` と所属を引いて判定する。データのキーには `sub` ではなくアプリ独自の `userId`（ULID）を使う（DR で Cognito が切り替わっても紐付けられるように）。認可ロジックはミドルウェアに集約する
- **個人情報**: 正確な座標・住所・Webhook URL はアプリ層で暗号化してから保存する。ログには住所・座標・メールアドレス・トークンを出さない
- **ID**: ULID / UUID を使い、連番は使わない
- **フロントエンド**: `dangerouslySetInnerHTML` は使わない。長期トークンを `localStorage` に置かない
- **サプライチェーン**: 外部の GitHub Action はコミット SHA で固定する。`npm ci --ignore-scripts` を使い、ロックファイルをコミットする
- **公開リポジトリ**: 本名・メールアドレス・AWS アカウント ID をコミットしない（アカウント ID は `terraform.tfvars` や Secrets で渡す）。トークン・API キーは GitHub の Secrets か SSM Parameter Store に置き、Variables（平文でログに出る）には置かない。`terraform plan` の全文を PR・ログに出さない
- **冪等性**: 取り込み処理は `eventId` を使った条件付き書き込みで重複を排除する
- **新旧バージョンの共存**: カナリア中は新旧が同時に動き、ロールバックしてもデータは戻らない。属性・API の変更は「拡張 → 縮小」を別リリースで行い、新しいバージョンが書いたデータを古いバージョンが読めるようにする。書き込みには `writtenBy`（リリースの SHA）を付ける
- **マルチリージョン（DR）**: 東京（ap-northeast-1）がアクティブ、大阪（ap-northeast-3）がスタンバイ。リソースは両リージョンに作る。KMS はマルチリージョンキー、DynamoDB はグローバルテーブルを前提にする
- **DR の切り替え処理**: 大阪側の処理は東京の API に依存させない。切り替え・切り戻し・ロールバックは `opsctl` に実装し、CI・手元・watchdog から同じコードを呼ぶ。`--dry-run` を初期値にし、何度実行しても安全にする

## コマンド

```sh
# 初回のみ: コミット前に gitleaks で秘密情報を検査するフックを有効にする
git config core.hooksPath .githooks

# ローカル環境（DynamoDB Local :8000 / Mailpit SMTP :1025・画面 :8025）
docker compose up -d

# api（api/ で実行）
go vet ./... && go test -race -cover ./... && go run golang.org/x/vuln/cmd/govulncheck@v1.1.4 ./...
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.14.0 run ./...   # gosec を含む（設定は .golangci.yml）
go test -tags=integration ./...                  # 結合・認可・シナリオのテスト（DynamoDB Local が必要）
go test ./internal/jma -update                   # 電文パーサのゴールデンファイルを更新
go test -tags=integration ./internal/scenario -update   # シナリオの結果のゴールデンファイルを更新
go generate ./internal/apigen                    # openapi.yaml から Go の型を再生成
go run -tags local ./cmd/local                   # ローカル API サーバー（http://127.0.0.1:8080/api）
go run -tags local ./cmd/local -ingest           # 気象庁のフィードと P2P地震情報を1分ごとに取り込む（外部にアクセスする）
go run -tags local ./cmd/replay -list            # 災害シナリオの一覧
go run -tags local ./cmd/replay <シナリオ名>     # 災害シナリオの再現（-reset でローカルのデータを作り直す）
GEOCODER=static go run -tags local ./cmd/local   # 国土地理院の逆ジオコーダを呼ばずに動かす
# opsctl は未導入（AWS への構築時に追加）

# web（web/ で実行。Node は .nvmrc のバージョン）
npm ci --ignore-scripts
npm run lint && npm run typecheck && npm test && npm run build
npm run gen:api                      # openapi.yaml から TS の型を再生成
npm run dev:mock                     # MSW でモックした API で開発（?scenario=heavy-rain などで切り替え）
npm run dev:local                    # ローカル API サーバー（cmd/local）につないで開発
npx playwright install chromium webkit   # 初回のみ
npm run e2e                          # E2E（モック API。build:mock した静的出力を配信してテスト）

# CI（.github/workflows）
go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.7   # ワークフローの検査（リポジトリのルートで実行）

# infra
terraform fmt -check -recursive infra && tflint --recursive --chdir=infra
```

## 設計ドキュメント

- コンセプト: @docs/01_concept_overview.md
- データモデル: @docs/04_data_model.md
- システム構成: @docs/05_system_architecture.md
- デプロイフロー: @docs/06_deploy_flow.md
- セキュリティ: @docs/07_security.md
- テスト・動作検証: @docs/08_test_strategy.md
- リリース方式（ブルーグリーン・ダークリリース・カナリア・シャドー・ロールバック）: docs/09_release_strategy.md（デプロイ・リリース操作を変更するときに参照）
- DR（大阪リージョンへの切り替え・バックアップ）: docs/10_disaster_recovery.md（インフラ・データ・認証を変更するときに参照）
- Phase 2 の計画（範囲・順番・決定事項）: docs/11_phase2_plan.md（Phase 2 の機能を作るときに参照）
- 家族共有の設計（データ・認可・API・通知）: docs/12_family_sharing.md（家族共有・現地からの報告を作るときに参照）
- ユースケース: docs/02_use_case_scenarios.md、画面: docs/03_screens.md（必要なときに参照）

# WAF（docs/07 3.6・7章、docs/11 S1）。招待リンク（/invite）・招待の受け入れのように、外から書き込める入口を
# 公開する前に入れる。CloudFront に付ける Web ACL は us-east-1 に作る。
#
# - IP の評判リスト・レート制限: 最初から遮断する
# - 共通ルール・既知の悪性入力: 誤検知で利用者を止めないよう、最初は記録（COUNT）だけにする。
#   CloudWatch のメトリクスとサンプルで誤検知がないことを確かめてから waf_managed_rules_block = true にする
# - 費用: Web ACL $5 + ルール $1 × 5 + リクエスト $0.60/100万（月 約$10）。ログは費用を抑えるため出さず、
#   メトリクスとサンプル（無料）で確かめる

locals {
  waf_managed_rules = {
    # priority は小さいほど先に評価する。IP の評判は安く、明らかに悪いものを先に落とす
    ip-reputation = { priority = 10, name = "AWSManagedRulesAmazonIpReputationList", always_block = true }
    common        = { priority = 30, name = "AWSManagedRulesCommonRuleSet", always_block = false }
    bad-inputs    = { priority = 40, name = "AWSManagedRulesKnownBadInputsRuleSet", always_block = false }
  }
}

resource "aws_wafv2_web_acl" "web" {
  provider    = aws.us_east_1
  name        = "${local.prefix}-web"
  description = "saigai prod: CloudFront"
  scope       = "CLOUDFRONT"

  default_action {
    allow {}
  }

  # 招待の受け入れ（トークンの総当たり）。1つの IP から5分に10回まで（docs/12 4.3）
  rule {
    name     = "rate-invite-accept"
    priority = 0
    action {
      block {}
    }
    statement {
      rate_based_statement {
        limit                 = var.waf_invite_rate_limit
        evaluation_window_sec = 300
        aggregate_key_type    = "IP"
        scope_down_statement {
          byte_match_statement {
            search_string         = "/api/invites/"
            positional_constraint = "STARTS_WITH"
            field_to_match {
              uri_path {}
            }
            text_transformation {
              priority = 0
              type     = "LOWERCASE"
            }
          }
        }
      }
    }
    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "${local.prefix}-rate-invite-accept"
      sampled_requests_enabled   = true
    }
  }

  # 全体のレート制限。画面のポーリング（30〜60秒ごと）を数タブ開いていても届かない値にする
  rule {
    name     = "rate-per-ip"
    priority = 1
    action {
      block {}
    }
    statement {
      rate_based_statement {
        limit                 = var.waf_rate_limit
        evaluation_window_sec = 300
        aggregate_key_type    = "IP"
      }
    }
    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "${local.prefix}-rate-per-ip"
      sampled_requests_enabled   = true
    }
  }

  dynamic "rule" {
    for_each = local.waf_managed_rules
    content {
      name     = rule.key
      priority = rule.value.priority
      override_action {
        # none = ルールグループの判定（遮断）に従う。count = 記録だけ
        dynamic "none" {
          for_each = rule.value.always_block || var.waf_managed_rules_block ? [1] : []
          content {}
        }
        dynamic "count" {
          for_each = rule.value.always_block || var.waf_managed_rules_block ? [] : [1]
          content {}
        }
      }
      statement {
        managed_rule_group_statement {
          vendor_name = "AWS"
          name        = rule.value.name
        }
      }
      visibility_config {
        cloudwatch_metrics_enabled = true
        metric_name                = "${local.prefix}-${rule.key}"
        sampled_requests_enabled   = true
      }
    }
  }

  visibility_config {
    cloudwatch_metrics_enabled = true
    metric_name                = "${local.prefix}-web"
    sampled_requests_enabled   = true
  }
}

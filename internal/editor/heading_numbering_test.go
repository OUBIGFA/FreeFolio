package editor

import "testing"

func TestHasManualHeadingNumber(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		// Positive: Arabic single-level and multi-level prefixes.
		{"2. 快速开始", true},
		{"2.快速开始", true},
		{"01. 环境准备", true},
		{"2. Overview", true},
		{"2.", true},
		{"2.1 环境准备", true},
		{"2.1环境准备", true},
		{"2.1. 安装配置", true},
		{"2.1.3 架构设计", true},
		{"10.2.1 Overview", true},
		{"2.1: Overview", true},
		{"2.1：环境准备", true},
		{"2.1、环境准备", true},
		{"2.1) 环境准备", true},
		{"2.1）环境准备", true},
		{"2.1 - 概述", true},
		{"2.1", true},
		{"1、背景", true},
		{"01、总览", true},
		{"1) 准备", true},
		{"1)准备", true},
		{"1）准备", true},
		{"(1) 步骤", true},
		{"(1)步骤", true},
		{"（1）步骤", true},
		{"（12）概述", true},
		{"  2.1 环境准备", true},

		// Positive: Chinese numeral and ordinal chapter prefixes.
		{"一、总览", true},
		{"十二、附录", true},
		{"（一）总则", true},
		{"(二) 目标", true},
		{"一）原则", true},
		{"一) 原则", true},
		{"第一章 引言", true},
		{"第一章：引言", true},
		{"第 1 章 引言", true},
		{"第2节 环境准备", true},
		{"第 2.1 节 详解", true},
		{"第三部分 附录", true},
		{"第十二篇 总结", true},

		// Negative: plain prose, years, dates, versions, quantities, filenames, IPs.
		{"", false},
		{"   ", false},
		{"项目介绍", false},
		{"功能说明", false},
		{"Chapter", false},
		{"2026 年工作计划", false},
		{"2026. 年度回顾", false},
		{"2026.03 复盘", false},
		{"2026.12.30 日记", false},
		{"2026-12-30 日志", false},
		{"Python 3.12 新特性", false},
		{"v1.0.3 发布说明", false},
		{"0.9.5 更新日志", false},
		{"0.5 小时上手", false},
		{"0. 前言", false},
		{"00. 前言", false},
		{"1.0 正式版", false},
		{"2.0.0 迁移指南", false},
		{"1.05 倍速", false},
		{"01.05 会议纪要", false},
		{"192.168.1.1 服务器配置", false},
		{"3 个实用技巧", false},
		{"10 分钟入门", false},
		{"100% 测试覆盖", false},
		{"42", false},
		{"2.go 文件结构", false},
		{"1.md 说明", false},
		{"2.1.go 源码", false},
		{"2.1-alpha 说明", false},
		{"2.5GB 内存", false},
		{"3.14% 提升", false},
		{"1... 省略号", false},
		{"2.1.. 省略", false},
		{"1、、并列", false},
		{"1.2:30 比例", false},
		{"(1)+2 运算", false},
		{"(1)px", false},
		{"（1）+（2）", false},
		{"一体化设计", false},
		{"一般情况", false},
		{"一", false},
		{"第一次使用", false},
		{"第三方插件", false},
		{"第一步", false},
		{"第0章 无效", false},
		{"第 2.0 节 无效", false},
		{"第 3 章", false},
	}
	for _, tc := range cases {
		if got := hasManualHeadingNumber(tc.text); got != tc.want {
			t.Errorf("hasManualHeadingNumber(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

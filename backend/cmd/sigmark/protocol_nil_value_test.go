package main

import "testing"

// 一条 status=AVAILABLE 但 value 为 null 的参数，会让 valid() 走到按 key 的长度检查里
// 去解引用 nil 指针——服务端 panic，整次提交变成 500。
//
// 这不是理论问题：客户端探针抛异常、或某个手写的回放脚本漏了 value，
// 都会产出这个形状。所有按 key 判长度/形状的分支都必须在 AVAILABLE 大括号之前
// 先确认 value 非空。
func TestAvailableWithoutValueDoesNotPanic(t *testing.T) {
	for _, key := range []struct{ group, key string }{
		{"environment", "attestationChain"},
		{"environment", "attestationChallenge"},
		{"environment", "kernelProvenance"},
		{"environment", "selinuxVendorEvidence"},
		{"system", "romArtifactSha256"},
	} {
		row := Parameter{Group: key.group, Key: key.key, Label: "x", Source: "s",
			Status: "AVAILABLE", Value: nil}
		// 只要求不 panic；返回值必须是 false（AVAILABLE 却没有值，本身就是非法形状）。
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("%s.%s 在 value=nil 时 panic：%v", key.group, key.key, r)
				}
			}()
			if row.valid(4, latestFieldSet) {
				t.Fatalf("%s.%s：AVAILABLE 但没有值却被判合法", key.group, key.key)
			}
		}()
	}
}
package main

import (
	"path/filepath"
	"testing"
)

// 这些用例覆盖「卸载后残留 magpie」的挑选逻辑。真实的残留场景是：进程的可执行
// 文件已经被 rm -rf 掉（内核在 /proc/<pid>/exe 末尾标 "(deleted)"），但进程还
// 活着占着端口。Windows 上删不掉正在运行的 exe，所以这里用纯函数测挑选规则，
// 不依赖 /proc。

func TestOrphanCandidates(t *testing.T) {
	root := filepath.Join("/var", "apps", "magpiebridge", "var", "magpie", "versions")

	procs := []procInfo{
		// 该收：程序文件已删、路径在版本目录下
		{PID: 100, Exe: filepath.Join(root, "0.1.5219", "magpie"), Deleted: true},
		// 该收：更深一层子目录
		{PID: 101, Exe: filepath.Join(root, "0.1.5225", "bin", "magpie"), Deleted: true},
		// 不该收：文件还在（正常运行的托管 magpie）
		{PID: 200, Exe: filepath.Join(root, "0.1.5225", "magpie"), Deleted: false},
		// 不该收：用户自己装/系统服务的 magpie，不在版本目录下
		{PID: 300, Exe: "/usr/local/bin/magpie", Deleted: true},
		// 不该收：路径只是前缀相同（versions-old 不是 versions 的子目录）
		{PID: 301, Exe: "/var/apps/magpiebridge/var/magpie/versions-old/magpie", Deleted: true},
		// 不该收：目录本身就是 root
		{PID: 302, Exe: root, Deleted: true},
		// 不该收：控制台自己
		{PID: 400, Exe: filepath.Join(root, "0.1.5225", "magpie"), Deleted: true},
		// 不该收：PID 非法
		{PID: 0, Exe: filepath.Join(root, "0.1.5225", "magpie"), Deleted: true},
	}

	got := orphanCandidates(procs, root, 400)
	if len(got) != 2 {
		t.Fatalf("想要 2 个残留进程，得到 %d 个：%+v", len(got), got)
	}
	if got[0].PID != 100 || got[1].PID != 101 {
		t.Fatalf("残留进程 PID 不对：%+v", got)
	}
}

func TestOrphanCandidatesEmpty(t *testing.T) {
	if got := orphanCandidates(nil, "/x/magpie/versions", 1); len(got) != 0 {
		t.Fatalf("空进程表应返回空，得到 %+v", got)
	}
	// 全部健康：一个都不该收
	procs := []procInfo{{PID: 7, Exe: "/x/magpie/versions/1/magpie", Deleted: false}}
	if got := orphanCandidates(procs, "/x/magpie/versions", 1); len(got) != 0 {
		t.Fatalf("健康进程不该被收，得到 %+v", got)
	}
}

// Package runlock 提供「同一数据目录只允许一个监督进程」的锁。
//
// 背景：fnOS 的 cmd/main 用「进程在不在」判断应用状态，一旦判断失准就会重复调用 start。
// 监督进程自己再加一道 flock，避免一次误判叠出多套 core/admin（真实现场出现过 4 套）。
package runlock

// Command nsisart 把应用图标排进奶白底，写成 NSIS 安装器用的两张 24 位 BMP：欢迎页和完成页的侧边图，以及页眉图。
//
// 在仓库根目录用 go run ./scripts/nsisart 调用。它只生成图片，不编译安装包。生成结果提交进仓库，CI 不需要重新生成。
package main

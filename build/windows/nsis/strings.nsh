# strings.nsh holds the installer's own texts in English and Simplified Chinese.
# It is included by project.nsi after the MUI_LANGUAGE lines, because ${LANG_*} only exist then.
# This file MUST stay UTF-8 with BOM: NSIS reads a Unicode script without BOM as the ANSI code page.

# Welcome page
LangString WELCOME_TITLE ${LANG_ENGLISH} "Welcome to ${INFO_PRODUCTNAME}"
LangString WELCOME_TITLE ${LANG_SIMPCHINESE} "欢迎使用 ${INFO_PRODUCTNAME}"
LangString WELCOME_TEXT ${LANG_ENGLISH} "This wizard installs ${INFO_PRODUCTNAME} on your computer.$\r$\n$\r$\nClose ${INFO_PRODUCTNAME} if it is running, then click Next to continue."
LangString WELCOME_TEXT ${LANG_SIMPCHINESE} "此向导会把 ${INFO_PRODUCTNAME} 安装到这台电脑上。$\r$\n$\r$\n如果 ${INFO_PRODUCTNAME} 正在运行,请先退出,再点击「下一步」继续。"

# Finish page
LangString FINISH_TITLE ${LANG_ENGLISH} "${INFO_PRODUCTNAME} is installed"
LangString FINISH_TITLE ${LANG_SIMPCHINESE} "${INFO_PRODUCTNAME} 已安装完成"
LangString FINISH_TEXT ${LANG_ENGLISH} "Setup has finished. Click Finish to close the wizard."
LangString FINISH_TEXT ${LANG_SIMPCHINESE} "安装已经完成,点击「完成」关闭向导。"
LangString RUN_TEXT ${LANG_ENGLISH} "Run ${INFO_PRODUCTNAME}"
LangString RUN_TEXT ${LANG_SIMPCHINESE} "运行 ${INFO_PRODUCTNAME}"

# Messages from wails_tools.nsh (see the WAILS_* defines in project.nsi)
LangString WIN10_TEXT ${LANG_ENGLISH} "This product is only supported on Windows 10 (Server 2016) and later."
LangString WIN10_TEXT ${LANG_SIMPCHINESE} "此产品只支持 Windows 10(Server 2016)及更高版本。"
LangString ARCH_TEXT ${LANG_ENGLISH} "This product can't be installed on the current Windows architecture. Supports: ${ARCH}"
LangString ARCH_TEXT ${LANG_SIMPCHINESE} "此产品无法安装在当前的 Windows 架构上。支持:${ARCH}"
LangString WEBVIEW_TEXT ${LANG_ENGLISH} "Installing: WebView2 Runtime"
LangString WEBVIEW_TEXT ${LANG_SIMPCHINESE} "正在安装:WebView2 运行时"

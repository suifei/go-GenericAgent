# ClawHub 技能安装 SOP

> ⚠ ClawHub 页面内容较大（实测 >33K tokens），必须遵守 `tmwebdriver_sop` 的"外部大型页面读取策略"，严禁默认全量扫描。

## Step 1：导航到技能页
```js
web_execute_js: location.href='https://clawhub.ai/{author}/{skill}'
```
等待页面加载（约 1-2s），不需要轮询。

## Step 2：读取元数据（强制 text_only）
```
web_scan(text_only=True)
```
提取以下字段（记入 working memory）：
- 技能名称、描述
- 安装命令（如 `pip install ...`）
- 依赖项 / 第三方包名
- 所需环境变量

⚠ 若关键信息被 `[omitted]`，用 JS 精准提取：
```js
return document.querySelector('main, article').innerText.slice(0, 4000);
```

## Step 3：安全验证（必做，不可跳过）
对安装命令中涉及的每个第三方包 / CLI：
- [ ] 包名与 ClawHub 页面描述一致（防拼写投毒）
- [ ] maintainer 与技能作者匹配（或知名可信组织）
- [ ] PyPI / npm 页面下载量正常，最近更新时间合理
- [ ] 若含 CLI 工具，GitHub repo 存在且非可疑 fork

有任何疑点 → **停止，向用户列出疑点，等待确认后再继续**，不擅自安装。

## Step 4：执行安装
仅执行从 ClawHub 页面元数据中明确给出的安装命令，不自行补充额外依赖。

## Step 5：完成配置
按技能页 Setup / Configuration 说明配置（环境变量、API Key 等）。
- 只使用从 ClawHub 页面可验证的配置项
- 缺失配置 → 一次性列清单问用户，不猜测默认值，不发明缺失字段

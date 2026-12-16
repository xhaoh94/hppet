//! `ui-kit`：把 `src/components/ui.tsx` 的通用组件映射到 cpui 控件。

use std::fmt::Display;

use cpui::{
    Badge, Button, Container, Element, IconName, Style, TextInput, Tone, Ui,
};

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ButtonKind {
    Primary,
    Outline,
    Ghost,
    Danger,
}

/// 对应 `Button`：默认 `Outline`，`small()`/`icon()`/`.loading(bool)` 可直接链式设置。
pub fn button<'u, 'a>(
    ui: &'u mut Ui<'a>,
    label: impl Display,
    kind: ButtonKind,
) -> Element<'u, 'a, Button> {
    let button = ui.button(label);
    match kind {
        ButtonKind::Primary => button.primary(),
        ButtonKind::Outline => button.outline(),
        ButtonKind::Ghost => button.ghost(),
        ButtonKind::Danger => button.danger(),
    }
}

/// 对应 `Card`：带边框、圆角与玻璃高光的卡片容器。
pub fn card<'u, 'a>(ui: &'u mut Ui<'a>) -> Container<'u, 'a> {
    ui.card()
}

/// 无内边距的卡片，用于需要自定义分区（标题栏/列表/滚动区）的卡片。
pub fn plain_card<'u, 'a>(ui: &'u mut Ui<'a>) -> Container<'u, 'a> {
    let t = ui.theme();
    let style = Style::column()
        .w_fill()
        .bg(t.surface)
        .border(1, t.border)
        .rounded(t.radius_lg)
        .shadow(12, 2, t.shadow);
    ui.container(style)
}

/// 对应细分割线（卡片内部的分区线）。
pub fn divider(ui: &mut Ui<'_>) {
    let color = ui.theme().border.alpha(0.7);
    ui.container(Style::row().w_fill().h(1).bg(color));
}

/// 对应旧版的圆角分段按钮组；返回本帧被点击的项。
pub fn segmented(ui: &mut Ui<'_>, options: &[(&str, bool)]) -> Option<usize> {
    let t = ui.theme();
    let border = t.border;
    let track = t.background;
    let active_bg = t.muted;
    let mut clicked = None;
    ui.container(
        Style::row()
            .gap(2)
            .p(2)
            .rounded(8)
            .border(1, border)
            .bg(track),
    )
    .children(|ui| {
        for (index, (label, active)) in options.iter().enumerate() {
            let t = ui.theme();
            let active = *active;
            let style = Style::row()
                .px(10)
                .py(3)
                .rounded(6)
                .items_center()
                .justify_center()
                .bg(if active { active_bg } else { track });
            let fg = if active { t.foreground } else { t.muted_foreground };
            let hover_bg = t.muted;
            let (_, response) = ui
                .container(style)
                .hover(move |s| s.bg(hover_bg))
                .children_with_response(|ui| {
                    let t = ui.theme();
                    let text = ui.text(*label).text_size(12.0).text_color(fg);
                    if active {
                        text.font_medium();
                    } else {
                        text.font_normal();
                    }
                    let _ = t;
                });
            if response.clicked() {
                clicked = Some(index);
            }
        }
    });
    clicked
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum BadgeTone {
    Neutral,
    Ok,
    Warn,
    Danger,
    Brand,
}

/// 对应 `Badge` 的 tone 映射。
pub fn badge<'u, 'a>(
    ui: &'u mut Ui<'a>,
    text: impl Display,
    tone: BadgeTone,
) -> Element<'u, 'a, Badge> {
    let badge = ui.badge(text);
    let tone = match tone {
        BadgeTone::Neutral => Tone::Neutral,
        BadgeTone::Ok => Tone::Success,
        BadgeTone::Warn => Tone::Warning,
        BadgeTone::Danger => Tone::Danger,
        BadgeTone::Brand => Tone::Accent,
    };
    badge.tone(tone)
}

/// 对应 `Switch`：返回本帧是否切换。
pub fn switch<'u, 'a>(ui: &'u mut Ui<'a>, on: &'u mut bool, label: &str) -> bool {
    ui.switch(on, label).changed()
}

/// 对应 `Check`：复选框 + 标签 + 可选提示。
pub fn check(ui: &mut Ui<'_>, checked: &mut bool, label: impl Display, tip: Option<&str>) -> bool {
    let mut changed = false;
    ui.row().gap(6).items_center().children(|ui| {
        if ui.checkbox(checked, label).changed() {
            changed = true;
        }
        if let Some(text) = tip {
            hint(ui, text);
        }
    });
    changed
}

/// 对应 `Hint`：鼠标悬停显示说明，点击问号打开说明弹窗（触屏没有悬停）。
pub fn hint(ui: &mut Ui<'_>, text: &str) {
    let t = ui.theme();
    let (_, response) = ui
        .container(
            Style::row()
                .w(16)
                .h(16)
                .rounded(8)
                .items_center()
                .justify_center()
                .bg(t.border.alpha(0.45)),
        )
        .children_with_response(|ui| {
            let t = ui.theme();
            ui.text("?")
                .text_size(10.0)
                .font_medium()
                .text_color(t.muted_foreground);
        });
    ui.tooltip(&response, text);
    if response.clicked() {
        ui.open_dialog(text);
    }
    ui.dialog(text).title("说明").children(|ui| {
        let t = ui.theme();
        ui.text(text)
            .text_size(13.0)
            .text_color(t.foreground);
        ui.row().w_fill().justify_end().children(|ui| {
            if ui.button("知道了").primary().clicked() {
                ui.close_dialog(text);
            }
        });
    });
}

/// 对应 `Field`：标签 + 可选说明 + 表单控件。
pub fn field<'a, R>(
    ui: &mut Ui<'a>,
    label: impl Display,
    hint_text: Option<&str>,
    children: impl FnOnce(&mut Ui<'a>) -> R,
) -> R {
    let field = ui.field(label);
    match hint_text {
        Some(text) => field.description(text).children(children),
        None => field.children(children),
    }
}

/// 对应 `Input`：占满宽度的单行输入框。
pub fn input<'u, 'a>(
    ui: &'u mut Ui<'a>,
    value: &'u mut String,
    placeholder: &str,
) -> Element<'u, 'a, TextInput<'u>> {
    ui.text_input(value).placeholder(placeholder).w_fill()
}

/// 对应 `Textarea`：占满宽度的多行输入框。
pub fn textarea<'u, 'a>(
    ui: &'u mut Ui<'a>,
    value: &'u mut String,
    placeholder: &str,
) -> Element<'u, 'a, TextInput<'u>> {
    ui.textarea(value).placeholder(placeholder).w_fill()
}

/// 对应 `Spinner`。
pub fn spinner(ui: &mut Ui<'_>) {
    ui.spinner();
}

/// 对应 `Empty`：图标 + 标题 + 描述。
pub fn empty(ui: &mut Ui<'_>, icon: IconName, title: &str, desc: &str) {
    ui.empty(title).icon(icon).description(desc);
}

/// 对应 `PageHeader`：<768px 时纵向排列，桌面端标题与操作左右对齐。
pub fn page_header<'a>(
    ui: &mut Ui<'a>,
    title: &str,
    desc: Option<&str>,
    right: impl FnOnce(&mut Ui<'a>),
) {
    let narrow = ui.window_size().0 < crate::layout::BREAKPOINT;
    if narrow {
        ui.column().w_fill().gap(10).children(|ui| {
            header_title(ui, title, desc);
            ui.row().gap(8).items_center().children(right);
        });
    } else {
        ui.row()
            .w_fill()
            .gap(16)
            .items_end()
            .justify_between()
            .children(|ui| {
                ui.column().gap(4).min_w(0).w_fill().children(|ui| {
                    header_title(ui, title, desc);
                });
                ui.row().gap(8).items_center().children(right);
            });
    }
}

fn header_title(ui: &mut Ui<'_>, title: &str, desc: Option<&str>) {
    ui.title(title).font_semibold();
    if let Some(desc) = desc {
        ui.text(desc).muted().text_sm();
    }
}

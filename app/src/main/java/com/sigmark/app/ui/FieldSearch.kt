package com.sigmark.app.ui

// 搜索框：列表第 2 层的输入条，带占位文案与「清除」。
// 拆出来的理由：它只吃一个字符串和一个回调，是最独立的一块，
// 独立成文件后改搜索框的形态（放大镜、清除按钮）不必动屏幕骨架。

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

@Composable
internal fun SearchBox(value: String, onChange: (String) -> Unit, modifier: Modifier = Modifier) {
    Surface(modifier = modifier, color = CardColor, shape = RoundedCornerShape(RadiusSmall),
        border = BorderStroke(1.dp, Stroke)) {
        Row(Modifier.fillMaxWidth().height(45.dp).padding(horizontal = Space.Md),
            verticalAlignment = Alignment.CenterVertically) {
            // 这个放大镜是装饰字形，不做字阶（唯一允许的 fontSize 例外）
            Text("⌕", color = Teal, fontSize = 22.sp)
            Spacer(Modifier.width(Space.Sm))
            Box(Modifier.weight(1f)) {
                if (value.isEmpty()) Text("搜索字段 / 数值 / 来源", color = Muted,
                    style = MaterialTheme.typography.labelMedium)
                BasicTextField(value, onValueChange = onChange, singleLine = true,
                    textStyle = MaterialTheme.typography.labelMedium.copy(color = InkText),
                    modifier = Modifier.fillMaxWidth())
            }
            if (value.isNotEmpty()) Text("清除", color = Teal, style = MaterialTheme.typography.labelMedium,
                modifier = Modifier.clickable { onChange("") }.padding(Space.Xs))
        }
    }
}

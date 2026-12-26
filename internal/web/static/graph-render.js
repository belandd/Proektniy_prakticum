// Возвращает области видимых подписей для обработки кликов по папкам.
function drawTeamPulseGraph(ctx, {w, h, panX, panY, scale, nodes, links, folders, hover, selected}) {
  const folderLabels = [];
  ctx.clearRect(0, 0, w, h);
  const focus = hover || selected;
  const visible = new Set([focus]);
  const x = n => w / 2 + panX + n.x * scale;
  const y = n => h / 2 + panY + n.y * scale;
  for (const {source, target, weight} of links) {
    const lit = focus === source || focus === target ||
      (focus?.center && source.files) || (focus?.folder && target === focus.folder);
    if (lit) { visible.add(source); visible.add(target); }
    ctx.globalAlpha = lit ? .8 : focus ? .06 : .34;
    ctx.strokeStyle = lit || source.center || source.files ? source.color : '#8695a3';
    ctx.lineWidth = (.55 + Math.log1p(weight) * .85) * Math.min(scale, 1.5);
    ctx.beginPath();
    ctx.moveTo(x(source), y(source));
    ctx.lineTo(x(target), y(target));
    ctx.stroke();
  }
  const labels = [];
  for (const n of nodes) {
    const r = n.r * scale;
    ctx.globalAlpha = !focus || visible.has(n) ? 1 : .16;
    ctx.fillStyle = n.color;
    ctx.beginPath();
    ctx.arc(x(n), y(n), r, 0, 2 * Math.PI);
    ctx.fill();
    if (n === selected || n === hover) {
      ctx.beginPath();
      ctx.arc(x(n), y(n), r + 4, 0, 2 * Math.PI);
      ctx.strokeStyle = n.color;
      ctx.lineWidth = 1.6;
      ctx.stroke();
    }
  }
  // При отдалении оставляем названия папок вместо подписей отдельных файлов.
  ctx.globalAlpha = 1;
  ctx.textAlign = 'center';
  ctx.lineWidth = 4;
  ctx.strokeStyle = 'white';
  ctx.font = '500 13px Onest, sans-serif';
  ctx.fillStyle = '#086b9e';
  for (const folder of folders) {
    if (focus && !visible.has(folder)) continue;
    const text = folder.label.length > 26 ? '…/' + folder.label.slice(-23) : folder.label;
    const half = ctx.measureText(text).width / 2 + 5;
    const cx = x(folder), cy = y(folder) - folder.r * scale - 5;
    if (labels.some(l => Math.abs(l.x - cx) < half + l.half && Math.abs(l.y - cy) < 19)) continue;
    const label = {x: cx, y: cy, half, folder};
    labels.push(label);
    folderLabels.push(label);
    ctx.strokeText(text, cx, cy);
    ctx.fillText(text, cx, cy);
  }
  ctx.fillStyle = '#2A2A2D';
  for (const n of [focus, ...nodes]) {
    if (!n || n.files || (focus && !visible.has(n))) continue;
    if (!focus && !n.center && scale < (n.file ? .72 : .38)) continue;
    ctx.font = n.file ? '13px Onest, sans-serif' : '500 15px Onest, sans-serif';
    const text = n.label.length > 35 ? n.label.slice(0, 31) + '…' : n.label;
    const half = ctx.measureText(text).width / 2 + 5;
    const cx = x(n), cy = y(n) + n.r * scale + 21;
    if (labels.some(l => Math.abs(l.x - cx) < half + l.half && Math.abs(l.y - cy) < 19)) continue;
    labels.push({x: cx, y: cy, half});
    ctx.strokeText(text, cx, cy);
    ctx.fillText(text, cx, cy);
  }
  return folderLabels;
}

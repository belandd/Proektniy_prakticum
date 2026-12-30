// Возвращает области видимых подписей для обработки кликов по папкам.
function drawTeamPulseGraph(ctx, {w, h, panX, panY, scale, nodes, links, folders, hover, selected}) {
  const folderLabels = [];
  ctx.clearRect(0, 0, w, h);
  const focus = hover || selected;
  const visible = new Set([focus]);
  const x = n => w / 2 + panX + n.x * scale;
  const y = n => h / 2 + panY + n.y * scale;
  const styles = getComputedStyle(ctx.canvas?.closest?.('.graph') || document.documentElement);
  const theme = (key,fallback) => styles.getPropertyValue('--'+key).trim() || fallback;
  const palette = {accent:theme('accent','#1DAFF7'),peer:theme('peer','#495E70'),file:theme('file','#8B9CA9'),folder:theme('folder','#0B79B2')};
  const nodeColor = n => palette[n.colorToken] || n.color || palette.file;
  const dark = document.documentElement.dataset.theme === 'dark';
  for (const {source, target, weight, kind} of links) {
    const lit = focus === source || focus === target ||
      (focus?.center && source.files) || (focus?.folder && target === focus.folder);
    if (lit) { visible.add(source); visible.add(target); }
    const recommendation=kind==='recommendation';
    ctx.globalAlpha = lit ? .88 : focus ? .08 : recommendation ? (dark ? .65 : .41) : kind==='change' ? (dark ? .65 : .49) : (dark ? .50 : .34);
    ctx.strokeStyle = recommendation ? theme('graph-recommended','#1DAFF7') : lit ? nodeColor(source) : kind==='change' ? theme('accent','#1DAFF7') : theme('graph-edge','#8b9ca9');
    ctx.lineWidth = (.6 + Math.log1p(Math.max(0,Number(weight)||0)) * .45) * Math.min(scale, 1.5);
    // Dashed links mean a recommendation (not a witnessed work relation).
    ctx.setLineDash?.(recommendation ? [4,4] : []);
    ctx.beginPath();
    ctx.moveTo(x(source), y(source));
    ctx.lineTo(x(target), y(target));
    ctx.stroke();
  }
  ctx.setLineDash?.([]);
  const labels = [];
  for (const n of nodes) {
    const r = n.r * scale;
    ctx.globalAlpha = !focus || visible.has(n) ? 1 : .16;
    ctx.fillStyle = nodeColor(n);
    ctx.beginPath();
    ctx.arc(x(n), y(n), r, 0, 2 * Math.PI);
    ctx.fill();
    if (n.pr || n === selected || n === hover) {
      ctx.beginPath();
      ctx.arc(x(n), y(n), r + 4, 0, 2 * Math.PI);
      ctx.strokeStyle = nodeColor(n);
      ctx.lineWidth = n.pr ? 2 : 1.6;
      ctx.stroke();
    }
  }
  // При отдалении оставляем названия папок вместо подписей отдельных файлов.
  ctx.globalAlpha = 1;
  ctx.textAlign = 'center';
  ctx.lineWidth = 4;
  ctx.strokeStyle = theme('plot',theme('canvas','#F3F6F8'));
  ctx.font = '500 13px Onest, sans-serif';
  ctx.fillStyle = theme('accent-deep','#0B7FC0');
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
  ctx.fillStyle = theme('ink','#2A2D30');
  for (const n of [focus, ...nodes]) {
    if (!n || n.files || (focus && !visible.has(n) && !n.pr)) continue;
    if (!focus && !n.center && scale < (n.file ? .72 : .38)) continue;
    ctx.font = n.pr ? '600 14px Onest, sans-serif' : n.file ? '12px Onest, sans-serif' : '500 13px Onest, sans-serif';
    const text = n.label.length > 35 ? n.label.slice(0, 31) + '…' : n.label;
    const half = ctx.measureText(text).width / 2 + 5;
    const cx = x(n), cy = y(n) + n.r * scale + 17;
    if (labels.some(l => Math.abs(l.x - cx) < half + l.half && Math.abs(l.y - cy) < 19)) continue;
    labels.push({x: cx, y: cy, half});
    ctx.strokeText(text, cx, cy);
    ctx.fillText(text, cx, cy);
  }
  return folderLabels;
}

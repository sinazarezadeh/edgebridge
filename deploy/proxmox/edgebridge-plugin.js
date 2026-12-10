/* EdgeBridge Proxmox UI bridge. The installer replaces the controller URL marker. */
(function () {
  function init() {
    if (window.__edgebridge_loaded || !document.body) return;
    window.__edgebridge_loaded = true;
    var controller = '__EDGEBRIDGE_CONTROLLER_URL__';
    var button = document.createElement('button');
    button.textContent = 'EdgeBridge';
    button.id = 'edgebridge-launcher';
    button.setAttribute('aria-label', 'Open EdgeBridge');
    button.setAttribute('type', 'button');
    Object.assign(button.style, { position:'fixed', right:'18px', bottom:'18px', zIndex:99999, border:0, borderRadius:'8px', padding:'10px 16px', background:'#2563eb', color:'#fff', fontWeight:'600', boxShadow:'0 4px 14px #0005', cursor:'pointer' });
    button.onclick = function () {
      var shade = document.createElement('div'); Object.assign(shade.style, { position:'fixed', inset:0, zIndex:100000, background:'#0008', padding:'3vh 3vw' });
      var panel = document.createElement('div'); Object.assign(panel.style, { position:'relative', width:'100%', height:'100%', background:'#fff', borderRadius:'10px', overflow:'hidden' });
      var close = document.createElement('button'); close.textContent='×'; close.setAttribute('type', 'button'); Object.assign(close.style, { position:'absolute', right:'8px', top:'6px', zIndex:2, border:0, borderRadius:'50%', width:'34px', height:'34px', background:'#111827', color:'#fff', fontSize:'22px', cursor:'pointer' }); close.onclick=function(){shade.remove()};
      var frame=document.createElement('iframe'); frame.src=controller; frame.title='EdgeBridge'; Object.assign(frame.style,{width:'100%',height:'100%',border:0}); panel.appendChild(frame); panel.appendChild(close); shade.appendChild(panel); document.body.appendChild(shade);
    };
    document.body.appendChild(button);
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init, { once:true });
  else init();
  var attempts = 0;
  var retry = setInterval(function () {
    if (window.__edgebridge_loaded || ++attempts > 20) return clearInterval(retry);
    init();
  }, 250);
})();

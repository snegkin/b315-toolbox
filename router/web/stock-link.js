/* b315-toolbox: ссылка на новую страницу в меню заводской, заметная среди остальных пунктов */
(function () {
    var css = '#menu_b315 a,#menu_b315 a:hover,#menu_b315 a:active{display:inline-block;height:28px;margin:6px 8px;padding:0 14px;border-radius:14px;text-decoration:none;' +
        'background:#ff8a00;background:linear-gradient(#ffb03a,#f27200);box-shadow:0 0 6px 1px rgba(255,150,30,.7);animation:b315glow 1.8s ease-in-out infinite}' +
        '#menu_b315 a span,#menu_b315 a:hover span,#menu_b315 a:active span{display:inline;margin:0;padding:0;background:none;color:#2b1400;font-weight:bold;line-height:28px}' +
        '#menu_b315{background:none}#menu_b315 a:hover{background:#ffc15e}' +
        '@keyframes b315glow{50%{box-shadow:0 0 16px 5px rgba(255,170,50,.95)}}' +
        '@media (prefers-reduced-motion:reduce){#menu_b315 a{animation:none}}';
    var n = 0, t = setInterval(function () {
        var u = $('#union_main_menu ul').first();
        if (u.length && !$('#menu_b315').length) {
            if (!$('#b315_css').length) { $('head').append($('<style id="b315_css" type="text/css"></style>').text(css)); }
            u.append($('<li id="menu_b315"></li>').append($('<a><span>Toolbox</span></a>').attr('href', 'http://' + location.hostname + ':5080/')));
        }
        if (++n > 40) { clearInterval(t); }
    }, 500);
})();

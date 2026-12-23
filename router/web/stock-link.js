/* b315-toolbox: ссылка на новую страницу в меню заводской */
(function () {
    var n = 0, t = setInterval(function () {
        var u = $('#union_main_menu ul').first();
        if (u.length && !$('#menu_b315').length) {
            u.append($('<li id="menu_b315"></li>').append($('<a><span>Toolbox</span></a>').attr('href', 'http://' + location.hostname + ':5080/')));
        }
        if (++n > 40) { clearInterval(t); }
    }, 500);
})();

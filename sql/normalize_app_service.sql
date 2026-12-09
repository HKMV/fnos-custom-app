-- 把 app_service 里 customIcon 图标的绝对地址改写成网关相对路径
--
-- 背景：index.cgi（编译产物，源码不在本仓库）写死了
--       url = http://${host}/cgi/ThirdParty/customIcon/index.cgi/?toURL=<目标>
--       带着 <host> 的绝对地址在 FN Connect 中继域名下必然 403（"暂无权限访问该服务"），
--       所以库里的值必须落成 /app/customIcon 前缀的相对路径。
--
-- 影响面：单表 UPDATE，走 app_service 主键/普通行锁，MDL 为 SHARED_READ，
--         不阻塞读；命中行数等于被改写的图标数量，通常个位数 ~ 十几行。
--         未在你的生产库验证，先跑下面的预览语句看清楚再执行 UPDATE。

-- 预览（先跑这条）
-- SELECT id, service_name, url, default_url, full_url
--   FROM app_service
--  WHERE url         ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi'
--     OR default_url ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi'
--     OR full_url    ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi';

UPDATE app_service SET
    url         = regexp_replace(url,         '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi/?', '/app/customIcon/'),
    default_url = regexp_replace(default_url, '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi/?', '/app/customIcon/'),
    full_url    = regexp_replace(full_url,    '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi/?', '/app/customIcon/')
WHERE url         ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi'
   OR default_url ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi'
   OR full_url    ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi'
RETURNING id, service_name, url;

-- 执行方式（fnOS 上 postgres 走 peer 认证，必须切成 postgres 用户）：
--   sudo -u postgres psql -d appcenter -f /tmp/normalize_app_service.sql
--
-- 回滚：前缀是唯一改动，把 '/app/customIcon/' 换回 'http://<你的NAS地址>/cgi/ThirdParty/customIcon/index.cgi/'
--       即可回到改动前（但这正是不可用状态，一般不需要回滚）。
--       网关服务本身在每次增删改图标后会自动再跑一次同样的 UPDATE，见
--       gateway/main.go 的 normalizeURLs()（可用 CUSTOMICON_NORMALIZE=0 关掉）。

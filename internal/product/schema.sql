-- Chạy mỗi lần backend khởi động. Chạy lại nhiều lần không tạo dữ liệu trùng.
CREATE TABLE IF NOT EXISTS products (
    id          BIGINT PRIMARY KEY,
    name        TEXT   NOT NULL,
    description TEXT   NOT NULL,
    price_vnd   BIGINT NOT NULL CHECK (price_vnd > 0),
    stock       INTEGER NOT NULL CHECK (stock >= 0)
);

-- 1.000 sản phẩm tính theo công thức từ id, không dùng random() hay now(),
-- nên mọi máy đều có dữ liệu giống hệt nhau.
INSERT INTO products (id, name, description, price_vnd, stock)
SELECT i,
       'Sản phẩm Flash Sale #' || i,
       'Mô tả của sản phẩm số ' || i,
       10000 + (i * 7919 % 990) * 1000, -- 10.000 đến 999.000 đồng
       1 + (i * 37 % 500)               -- 1 đến 500 cái
FROM generate_series(1, 1000) AS i
ON CONFLICT (id) DO NOTHING;

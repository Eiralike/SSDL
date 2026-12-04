INSERT INTO customers (full_name, email) VALUES
('Иван Петров','ivan@example.com'),
('Мария Сидорова','maria@example.com'),
('Алексей Смирнов','alexey@example.com');

INSERT INTO products (title, price) VALUES
('Ноутбук',75000.00),('Мышь',1500.00),
('Клавиатура',3500.00),('Монитор',22000.00);

INSERT INTO orders (customer_id, status) VALUES
(1,'completed'),(2,'processing'),(1,'new');

INSERT INTO order_items (order_id, product_id, quantity, unit_price) VALUES
(1,1,1,75000.00),(1,2,2,1500.00),
(2,4,1,22000.00),(3,3,1,3500.00);
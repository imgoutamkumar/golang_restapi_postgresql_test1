-- Drop child table first to satisfy foreign key constraints
DROP INDEX IF EXISTS idx_support_messages_ticket_id;
DROP TABLE IF EXISTS support_messages;

-- Drop trigger, indexes, and parent table
DROP TRIGGER IF EXISTS support_tickets_updated_at ON support_tickets;
DROP INDEX IF EXISTS idx_support_tickets_deleted_at;
DROP INDEX IF EXISTS idx_support_tickets_status;
DROP INDEX IF EXISTS idx_support_tickets_order_id;
DROP INDEX IF EXISTS idx_support_tickets_user_id;
DROP TABLE IF EXISTS support_tickets;
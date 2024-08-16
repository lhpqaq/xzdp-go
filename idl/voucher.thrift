// idl/voucher.thrift
namespace go voucher

struct Voucher {
    1: string ID (go.tag='gorm:"id"');
    2: string ShopID (go.tag='gorm:"shop_id"');
    3: string Title (go.tag='gorm:"title"');
    4: string SubTitle (go.tag='gorm:"sub_title"');
    5: string Rules (go.tag='gorm:"rules"');
    6: float64 PayValue (go.tag='gorm:"pay_value"');
    7: float64 ActualValue (go.tag='gorm:"actual_value"');
    8: string Type (go.tag='gorm:"type"');
    9: string Status (go.tag='gorm:"status"');
    10: string CreateTime (go.tag='gorm:"create_time"');
    11: string UpdateTime (go.tag='gorm:"update_time"');
}
